package kms_failure_modes

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// vaultHost is the Vault alias on the cluster bridge and the extra
	// SAN of its dev-TLS certificate, so RGW verifies the host name it dials.
	// setup.yaml has the same name in the addresses.
	vaultHost      = "tc-vault"
	vaultAuditFile = "/tmp/tc-kms-audit.json"
	// kmsKey is the KV v2 key of the SSE-KMS object, and kmsPolicy lets a token read it.
	kmsKey    = "allowed"
	kmsPolicy = "rgw-read-owned"
)

// kmsVault is the test-owned Vault. The fixture never manages it; this
// type plays the KMS operator of the consumer's test.
type kmsVault struct {
	Container testcontainers.Container
	CA        []byte
	rootToken string
	http      *http.Client
}

// startVault starts a dev server with TLS and an audit log on the cluster's
// network.
func startVault(lab *harness.Lab) *kmsVault {
	t := lab.T
	t.Helper()
	const image = "hashicorp/vault:1.21.4"
	vault := &kmsVault{rootToken: rand.Text()}
	opts := []testcontainers.ContainerCustomizer{
		network.WithNetworkName([]string{vaultHost}, bridgeName(lab)),
		testcontainers.WithExposedPorts("8200/tcp"),
		testcontainers.WithEnv(map[string]string{"VAULT_DEV_ROOT_TOKEN_ID": vault.rootToken}),
		testcontainers.WithEntrypoint("vault"),
		// The dev server writes its CA and certificate into an existing
		// directory; the extra SAN is the bridge alias RGW dials.
		testcontainers.WithCmd("server", "-dev", "-dev-no-store-token", "-dev-listen-address=0.0.0.0:8200", "-dev-tls", "-dev-tls-cert-dir=/tmp", "-dev-tls-san="+vaultHost),
		testcontainers.WithWaitStrategy(wait.ForAll(wait.ForListeningPort("8200/tcp"), wait.ForFile("/tmp/vault-ca.pem"))),
		// Dev-server logs contain the root token.
		testcontainers.WithLogger(log.New(io.Discard, "", 0)),
	}
	var err error
	vault.Container, err = testcontainers.Run(lab.Ctx, image, opts...)
	if vault.Container != nil {
		testcontainers.CleanupContainer(t, vault.Container)
	}
	if err != nil {
		t.Fatal("start test Vault (logs redacted)")
	}
	reader, err := vault.Container.CopyFileFromContainer(lab.Ctx, "/tmp/vault-ca.pem")
	if err != nil {
		t.Fatal(err)
	}
	vault.CA, err = io.ReadAll(reader)
	_ = reader.Close()
	roots := x509.NewCertPool()
	if err != nil || !roots.AppendCertsFromPEM(vault.CA) {
		t.Fatal("Vault dev-TLS CA unreadable")
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	t.Cleanup(transport.CloseIdleConnections)
	vault.http = &http.Client{Transport: transport, Timeout: 20 * time.Second}
	t.Logf("Vault dev-TLS image=%s", image)
	vault.call(lab, http.MethodPut, "/v1/sys/audit/tc", map[string]any{"type": "file", "options": map[string]string{"file_path": vaultAuditFile}}, http.StatusNoContent)
	return vault
}

// call sends one management request with the root token and requires one of
// the wanted statuses.
func (vault *kmsVault) call(lab *harness.Lab, method, path string, data any, want ...int) []byte {
	lab.T.Helper()
	response := vault.do(lab, method, path, data)
	if !slices.Contains(want, response.Code) {
		// Vault bodies can contain keys and tokens.
		lab.T.Fatalf("Vault %s %s status=%d want=%v (body redacted)", method, path, response.Code, want)
	}
	return response.Body
}

// do resolves the mapped port on every call: when its bridge endpoint is
// reattached, Docker can publish the port on another host port.
func (vault *kmsVault) do(lab *harness.Lab, method, path string, data any) harness.S3Response {
	lab.T.Helper()
	endpoint, err := vault.Container.PortEndpoint(lab.Ctx, "8200/tcp", "https")
	if err != nil {
		lab.T.Fatal(err)
	}
	var body []byte
	if data != nil {
		body, err = json.Marshal(data)
		if err != nil {
			lab.T.Fatal("encode Vault request")
		}
	}
	request, err := http.NewRequestWithContext(lab.Ctx, method, endpoint+path, bytes.NewReader(body))
	if err != nil {
		lab.T.Fatal(err)
	}
	request.Header.Set("X-Vault-Token", vault.rootToken)
	request.Header.Set("Content-Type", "application/json")
	return harness.HTTPDo(lab.T, vault.http, request)
}

// createKMSKey creates the key of the SSE-KMS object and returns a token
// that reads only this key.
func (vault *kmsVault) createKMSKey(lab *harness.Lab) string {
	lab.T.Helper()
	vault.call(lab, http.MethodPost, "/v1/sys/mounts/tc", map[string]any{"type": "kv", "options": map[string]string{"version": "2"}}, http.StatusNoContent)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		lab.T.Fatal(err)
	}
	vault.call(lab, http.MethodPost, "/v1/tc/data/"+kmsKey, map[string]any{"data": map[string]string{"key": base64.StdEncoding.EncodeToString(key)}}, http.StatusOK)
	vault.call(lab, http.MethodPut, "/v1/sys/policies/acl/"+kmsPolicy, map[string]any{"policy": `path "tc/data/` + kmsKey + `" { capabilities = ["read"] }`}, http.StatusNoContent)
	return vault.createToken(lab, kmsPolicy)
}

// createToken issues a non-renewable token that has only policy.
func (vault *kmsVault) createToken(lab *harness.Lab, policy string) string {
	lab.T.Helper()
	created := vault.call(lab, http.MethodPost, "/v1/auth/token/create", map[string]any{
		"policies": []string{policy}, "no_default_policy": true, "ttl": "1h", "renewable": false,
	}, http.StatusOK)
	var auth struct {
		Auth struct {
			Token    string   `json:"client_token"`
			Policies []string `json:"policies"`
		} `json:"auth"`
	}
	if json.Unmarshal(created, &auth) != nil || auth.Auth.Token == "" || !slices.Equal(auth.Auth.Policies, []string{policy}) {
		lab.T.Fatal("Vault did not issue a token with exactly the requested policy")
	}
	return auth.Auth.Token
}

// revokeToken revokes a token and requires that Vault no longer knows it.
func (vault *kmsVault) revokeToken(lab *harness.Lab, token string) {
	lab.T.Helper()
	body := map[string]string{"token": token}
	vault.call(lab, http.MethodPost, "/v1/auth/token/revoke", body, http.StatusNoContent)
	vault.call(lab, http.MethodPost, "/v1/auth/token/lookup", body, http.StatusBadRequest, http.StatusForbidden)
}

func (vault *kmsVault) auditLog(lab *harness.Lab) []byte {
	lab.T.Helper()
	reader, err := vault.Container.CopyFileFromContainer(lab.Ctx, vaultAuditFile)
	if err != nil {
		lab.T.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(reader)
	if err != nil {
		lab.T.Fatal(err)
	}
	return data
}

// disconnectVault detaches Vault from the cluster's network.
func disconnectVault(lab *harness.Lab, vault *kmsVault) *fault.NetworkInterruption {
	t := lab.T
	t.Helper()
	cut, err := fault.InterruptNetwork(lab.Ctx, lab.Cluster, vault.Container, ceph.PublicNetworkPlane)
	if cut != nil {
		t.Cleanup(func() {
			cleanup, stop := context.WithTimeout(context.Background(), 30*time.Second)
			defer stop()
			if err := cut.Restore(cleanup); err != nil {
				t.Error(err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	attached, err := vault.Container.Networks(lab.Ctx)
	if err != nil || slices.Contains(attached, bridgeName(lab)) {
		t.Fatalf("Vault is still attached to the cluster bridge: %v %v", attached, err)
	}
	return cut
}

// reconnectVault attaches Vault at its original address and waits up to 90 seconds until
// the gateway answers the encrypted object. The first requests can still fail while RGW
// opens a new connection.
func reconnectVault(lab *harness.Lab, vault *kmsVault, g *gateways, cut *fault.NetworkInterruption) {
	t := lab.T
	t.Helper()
	if err := cut.Restore(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	address, err := vault.Container.ContainerIP(lab.Ctx)
	if err != nil || address != cut.OriginalAddress.String() {
		t.Fatalf("Vault reattached at %q, want %s: %v", address, cut.OriginalAddress, err)
	}
	answered, err := harness.Poll(lab.Ctx, 90*time.Second, 90*time.Second, 250*time.Millisecond, func(ctx context.Context) (int, bool, error) {
		response := harness.S3Do(t, ctx, g.trusted, "s3", http.MethodGet, bucket+"/encrypted", nil, nil)
		return response.Code, response.Code == http.StatusOK, nil
	})
	if err != nil {
		t.Fatalf("the encrypted object still has the status %d after Vault is back: %v", answered.Value, err)
	}
	t.Logf("KMS reconnect: first HTTP 200 after %s, %d attempts", answered.Elapsed.Round(time.Millisecond), answered.Attempts)
	// Docker publishes the ports again when the endpoint is reattached, so the
	// host port can differ. do resolves it on every request.
	vault.call(lab, http.MethodGet, "/v1/tc/metadata/"+kmsKey, nil, http.StatusOK)
}

// bridgeName returns the network of the cluster.
func bridgeName(lab *harness.Lab) string {
	lab.T.Helper()
	facts, err := ceph.FactsOf(lab.Cluster)
	if err != nil || facts.NetworkName == "" {
		lab.T.Fatal("cluster bridge unavailable")
	}
	return facts.NetworkName
}
