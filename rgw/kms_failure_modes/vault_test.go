package kms_failure_modes_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/network"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	// vaultHost is the Vault alias on the cluster bridge and the extra
	// SAN of its dev-TLS certificate, so RGW verifies the host name it dials.
	// setup.yaml has the same name in the addresses.
	vaultHost = "tc-vault"
	// The files that setup.yaml names. The two encryption modes take separate
	// tokens: SSE-KMS reads one KV-v2 key, SSE-S3 manages Transit keys. The CA
	// file serves both.
	kmsTokenFile   = "/tc/kms-token"
	sseS3TokenFile = "/tc/sse-s3-token"
	vaultCAFile    = "/tc/vault-ca.pem"
	vaultAuditFile = "/tmp/tc-kms-audit.json"
	kmsPolicy      = "rgw-read-owned"
	sseS3Policy    = "rgw-sse-s3-transit"
	controlKey     = "unrelated-control"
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
func startVault(t *testing.T, ctx context.Context, cluster *ceph.Container) *kmsVault {
	t.Helper()
	const image = "hashicorp/vault:1.21.4"
	vault := &kmsVault{rootToken: rand.Text()}
	opts := []testcontainers.ContainerCustomizer{
		network.WithNetworkName([]string{vaultHost}, bridgeName(t, cluster)),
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
	vault.Container, err = testcontainers.Run(ctx, image, opts...)
	if vault.Container != nil {
		testcontainers.CleanupContainer(t, vault.Container)
	}
	if err != nil {
		t.Fatal("start test Vault (logs redacted)")
	}
	reader, err := vault.Container.CopyFileFromContainer(ctx, "/tmp/vault-ca.pem")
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
	vault.Call(t, ctx, http.MethodPut, "/v1/sys/audit/tc", map[string]any{"type": "file", "options": map[string]string{"file_path": vaultAuditFile}}, http.StatusNoContent)
	return vault
}

// Call sends one management request with the root token and requires one of
// the wanted statuses.
func (vault *kmsVault) Call(t *testing.T, ctx context.Context, method, path string, data any, want ...int) []byte {
	t.Helper()
	response := vault.Do(t, ctx, method, path, data)
	if !slices.Contains(want, response.Code) {
		// Vault bodies can contain keys and tokens.
		t.Fatalf("Vault %s %s status=%d want=%v (body redacted)", method, path, response.Code, want)
	}
	return response.Body
}

// Do resolves the mapped port on every call: when its bridge endpoint is
// reattached, Docker can publish the port on another host port.
func (vault *kmsVault) Do(t *testing.T, ctx context.Context, method, path string, data any) harness.S3Response {
	t.Helper()
	endpoint, err := vault.Container.PortEndpoint(ctx, "8200/tcp", "https")
	if err != nil {
		t.Fatal(err)
	}
	var body []byte
	if data != nil {
		body, err = json.Marshal(data)
		if err != nil {
			t.Fatal("encode Vault request")
		}
	}
	request, err := http.NewRequestWithContext(ctx, method, endpoint+path, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Vault-Token", vault.rootToken)
	request.Header.Set("Content-Type", "application/json")
	return harness.HTTPDo(t, vault.http, request)
}

// Token issues a non-renewable token that has only policy.
func (vault *kmsVault) Token(t *testing.T, ctx context.Context, policy string) string {
	t.Helper()
	created := vault.Call(t, ctx, http.MethodPost, "/v1/auth/token/create", map[string]any{
		"policies": []string{policy}, "no_default_policy": true, "ttl": "1h", "renewable": false,
	}, http.StatusOK)
	var auth struct {
		Auth struct {
			Token    string   `json:"client_token"`
			Policies []string `json:"policies"`
		} `json:"auth"`
	}
	if json.Unmarshal(created, &auth) != nil || auth.Auth.Token == "" || !slices.Equal(auth.Auth.Policies, []string{policy}) {
		t.Fatal("Vault did not issue a token with exactly the requested policy")
	}
	return auth.Auth.Token
}

func (vault *kmsVault) Audit(t *testing.T, ctx context.Context) []byte {
	t.Helper()
	reader, err := vault.Container.CopyFileFromContainer(ctx, vaultAuditFile)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func bridgeName(t *testing.T, c *ceph.Container) string {
	t.Helper()
	facts, err := ceph.FactsOf(c)
	if err != nil || facts.NetworkName == "" {
		t.Fatal("cluster bridge unavailable")
	}
	return facts.NetworkName
}
