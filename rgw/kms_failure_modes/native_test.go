package kms_failure_modes_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
)

const (
	bucket = "/tc-kms"
	// s3Timeout bounds one S3 request. It is longer than
	// rgw_curl_low_speed_time in setup.yaml, so that a gateway answers although
	// Vault is unreachable.
	s3Timeout = time.Minute
)

// TestRGWKMSFailureModes observes reads of SSE-KMS objects while Vault refuses
// the token or is unreachable, and what happens to the Vault key of an SSE-S3
// bucket when the bucket is deleted.
func TestRGWKMSFailureModes(t *testing.T) {
	// Given a gateway that takes its keys from Vault, an SSE-KMS object that it
	// reads, and a second gateway that does not trust Vault.
	lab := harness.Start(t)
	c := newKMSCase(t, lab)
	c.requireEncryptedRead(t, "before revocation")

	// When Vault revokes the gateway's token and later leaves the network, and
	// when two SSE-S3 buckets are deleted, one whose key RGW may delete and one
	// whose key it may not.
	c.revokeToken(t)
	c.requireDenied(t)
	c.replaceToken(t)
	c.requireEncryptedRead(t, "replaced token")

	cut := c.disconnectVault(t)
	c.requireUnreachable(t)
	c.reconnectVault(t, cut)
	c.requireEncryptedRead(t, "KMS reconnected")

	permitted := c.deletePermittedBucket(t, "tc-sse-s3-removed")
	denied := c.deleteDeniedBucket(t, "tc-sse-s3-orphan")
	c.removeObjects(t)

	// Then every read failed and recovered as required above, and the two keys
	// show whether this release asks Vault to delete the key of a bucket.
	withPermission, withoutPermission, err := judgeKeys(permitted, denied)
	if err != nil {
		t.Fatal(err)
	}
	lab.Observe("key after bucket deletion with permission", withPermission)
	lab.Observe("key after bucket deletion without permission", withoutPermission)
}

// kmsCase is the cluster with the test-owned Vault, two gateways with their S3
// clients, and the owner and the objects written at setup.
type kmsCase struct {
	ctx     context.Context
	cluster *ceph.Container
	vault   *kmsVault
	// gateway trusts Vault's CA. Of clients, which reach both gateways, trusted
	// is the one of gateway.
	gateway        *rgw.Gateway
	clients        []harness.S3Client
	trusted        harness.S3Client
	user           *rgw.User
	kmsToken       string
	payload, plain []byte
	// object is the listing of the encrypted object at setup.
	object listedObject
}

type listedObject struct {
	Key  string `xml:"Key"`
	ETag string `xml:"ETag"`
	Size int64  `xml:"Size"`
}

// newKMSCase starts Vault with the keys of both encryption modes and two
// gateways: kms-trusted trusts Vault's CA, kms-wrong-ca an unrelated one. It
// writes one SSE-KMS object and one plain object in a bucket of one user.
func newKMSCase(t *testing.T, lab *harness.Lab) *kmsCase {
	t.Helper()
	c := &kmsCase{ctx: lab.Ctx, cluster: lab.Cluster, vault: startVault(t, lab.Ctx, lab.Cluster),
		payload: bytes.Repeat([]byte("external-kms-known-bytes\n"), 8192),
		plain:   []byte("object without server-side encryption")}
	c.kmsToken = c.createKMSKey(t)
	c.startGateways(t, lab, c.enableTransit(t))
	c.storeObjects(t)
	return c
}

// createKMSKey creates the KV v2 key of the SSE-KMS object and returns a token
// that reads only this key.
func (c *kmsCase) createKMSKey(t *testing.T) string {
	t.Helper()
	c.vault.Call(t, c.ctx, http.MethodPost, "/v1/sys/mounts/tc", map[string]any{"type": "kv", "options": map[string]string{"version": "2"}}, http.StatusNoContent)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	c.vault.Call(t, c.ctx, http.MethodPost, "/v1/tc/data/allowed", map[string]any{"data": map[string]string{"key": base64.StdEncoding.EncodeToString(key)}}, http.StatusOK)
	c.vault.Call(t, c.ctx, http.MethodPut, "/v1/sys/policies/acl/"+kmsPolicy, map[string]any{"policy": `path "tc/data/allowed" { capabilities = ["read"] }`}, http.StatusNoContent)
	return c.vault.Token(t, c.ctx, kmsPolicy)
}

// enableTransit lets RGW create and delete one Transit key per SSE-S3 bucket
// and returns the token for it. The control key belongs to nobody in this test
// and must survive every step.
func (c *kmsCase) enableTransit(t *testing.T) string {
	t.Helper()
	c.vault.Call(t, c.ctx, http.MethodPost, "/v1/sys/mounts/tctransit", map[string]any{"type": "transit"}, http.StatusNoContent)
	c.vault.Call(t, c.ctx, http.MethodPost, "/v1/tctransit/keys/"+controlKey, map[string]any{"type": "chacha20-poly1305", "derived": true}, http.StatusOK, http.StatusNoContent)
	c.permitKeyDeletion(t, true)
	return c.vault.Token(t, c.ctx, sseS3Policy)
}

// startGateways starts both gateways and creates the user. Every gateway reads
// the Ceph options of setup.yaml. What differs is the content of the files at those
// paths: the second one trusts an unrelated CA for the KMS leg. The certificate
// for S3 clients is the same for both.
func (c *kmsCase) startGateways(t *testing.T, lab *harness.Lab, sseS3Token string) {
	t.Helper()
	material, roots := harness.TLSCertificate(t)
	start := func(name string, trust []byte) *rgw.Gateway {
		file := func(path string, content []byte) testcontainers.ContainerFile {
			return testcontainers.ContainerFile{Reader: bytes.NewReader(content), ContainerFilePath: path, FileMode: 0o600}
		}
		gateway := lab.StartGateway(rgw.Config{Name: name, TLS: material, SkipUserCreation: true}, testcontainers.WithFiles(
			file(kmsTokenFile, []byte(c.kmsToken)), file(sseS3TokenFile, []byte(sseS3Token)), file(vaultCAFile, trust)))
		c.clients = append(c.clients, secureClient(t, lab.Ctx, gateway, roots))
		return gateway
	}
	c.gateway = start("kms-trusted", c.vault.CA)
	unrelated, _ := harness.TLSCertificate(t)
	start("kms-wrong-ca", unrelated.CertificatePEM)
	user, err := c.gateway.CreateUser(c.ctx, rgw.UserConfig{ID: "tc-kms-owner"})
	if err != nil {
		t.Fatal(err)
	}
	access, secret, err := user.CreationKey().Credentials()
	if err != nil {
		t.Fatal(err)
	}
	for i := range c.clients {
		c.clients[i].AccessKey, c.clients[i].SecretKey = access, secret
	}
	c.user, c.trusted = user, c.clients[0]
}

// secureClient returns a client without credentials for the HTTPS endpoint of
// gateway.
func secureClient(t *testing.T, ctx context.Context, gateway *rgw.Gateway, roots *x509.CertPool) harness.S3Client {
	t.Helper()
	endpoint, err := gateway.S3SecureEndpoint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	return harness.S3Client{Endpoint: endpoint, Region: gateway.Region, HTTP: &http.Client{Transport: transport, Timeout: s3Timeout}}
}

func (c *kmsCase) s3(t *testing.T, method, path string, payload []byte, headers http.Header) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, c.ctx, c.trusted, "s3", method, path, payload, headers)
}

func (c *kmsCase) storeObjects(t *testing.T) {
	t.Helper()
	harness.S3Require(t, c.s3(t, http.MethodPut, bucket, nil, nil), http.StatusOK)
	put := c.s3(t, http.MethodPut, bucket+"/encrypted", c.payload, http.Header{"X-Amz-Server-Side-Encryption": {"aws:kms"}, "X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id": {"allowed"}})
	harness.S3Require(t, put, http.StatusOK)
	if put.Headers.Get("X-Amz-Server-Side-Encryption") != "aws:kms" || put.Headers.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id") != "allowed" {
		t.Fatal("SSE-KMS response lacks the selected mode and key")
	}
	harness.S3Require(t, c.s3(t, http.MethodPut, bucket+"/plain", c.plain, nil), http.StatusOK)
	c.object = c.identity(t, c.trusted)
}

// removeObjects deletes the two objects, the bucket and the user.
func (c *kmsCase) removeObjects(t *testing.T) {
	t.Helper()
	for _, path := range []string{bucket + "/encrypted", bucket + "/plain", bucket} {
		harness.S3Require(t, c.s3(t, http.MethodDelete, path, nil, nil), http.StatusNoContent)
	}
	if err := c.user.Remove(c.ctx); err != nil {
		t.Fatal(err)
	}
}

// identity reads the listing of the encrypted object through client.
func (c *kmsCase) identity(t *testing.T, client harness.S3Client) listedObject {
	t.Helper()
	response := harness.S3Do(t, c.ctx, client, "s3", http.MethodGet, bucket+"?list-type=2&prefix=encrypted", nil, nil)
	harness.S3Require(t, response, http.StatusOK)
	var listing struct {
		Contents []listedObject `xml:"Contents"`
	}
	if xml.Unmarshal(response.Body, &listing) != nil || len(listing.Contents) != 1 || listing.Contents[0].Key != "encrypted" || listing.Contents[0].ETag == "" || listing.Contents[0].Size != int64(len(c.payload)) {
		t.Fatal("encrypted object listing identity unavailable")
	}
	return listing.Contents[0]
}

// requireEncryptedRead requires the exact bytes of the encrypted object as
// SSE-KMS, with an unchanged listing.
func (c *kmsCase) requireEncryptedRead(t *testing.T, step string) {
	t.Helper()
	read := c.s3(t, http.MethodGet, bucket+"/encrypted", nil, nil)
	harness.S3Require(t, read, http.StatusOK)
	if !bytes.Equal(read.Body, c.payload) || read.Headers.Get("X-Amz-Server-Side-Encryption") != "aws:kms" {
		t.Fatalf("%s: SSE-KMS read changed bytes or mode", step)
	}
	if c.identity(t, c.trusted) != c.object {
		t.Fatalf("%s: encrypted object identity changed", step)
	}
}

// revokeToken revokes the gateway's token and requires that Vault no longer
// knows it.
func (c *kmsCase) revokeToken(t *testing.T) {
	t.Helper()
	token := map[string]string{"token": c.kmsToken}
	c.vault.Call(t, c.ctx, http.MethodPost, "/v1/auth/token/revoke", token, http.StatusNoContent)
	c.vault.Call(t, c.ctx, http.MethodPost, "/v1/auth/token/lookup", token, http.StatusBadRequest, http.StatusForbidden)
}

// requireDenied requires that the encrypted object is refused and still listed
// as it was.
func (c *kmsCase) requireDenied(t *testing.T) {
	t.Helper()
	revoked := c.s3(t, http.MethodGet, bucket+"/encrypted", nil, nil)
	harness.S3Require(t, revoked, http.StatusForbidden)
	if harness.S3ErrorCode(revoked.Body) != "AccessDenied" || c.identity(t, c.trusted) != c.object {
		t.Fatal("revoked KMS token did not fail with AccessDenied on the retained object")
	}
}

// replaceToken puts a new token into the running gateway. RGW reads the token
// file on every Vault request, so replacing it at the same path with the same
// mode is enough.
func (c *kmsCase) replaceToken(t *testing.T) {
	t.Helper()
	c.kmsToken = c.vault.Token(t, c.ctx, kmsPolicy)
	if err := c.gateway.CopyToContainer(c.ctx, []byte(c.kmsToken), kmsTokenFile+".next", 0o600); err != nil {
		t.Fatal("stage replacement token")
	}
	code, _, err := c.gateway.Exec(c.ctx, []string{"mv", kmsTokenFile + ".next", kmsTokenFile}, tcexec.Multiplexed())
	if err != nil || code != 0 {
		t.Fatalf("replace token file: exit=%d", code)
	}
}

// disconnectVault detaches Vault from the cluster's network.
func (c *kmsCase) disconnectVault(t *testing.T) *fault.NetworkInterruption {
	t.Helper()
	cut, err := fault.InterruptNetwork(c.ctx, c.cluster, c.vault.Container, ceph.PublicNetworkPlane)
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
	attached, err := c.vault.Container.Networks(c.ctx)
	if err != nil || slices.Contains(attached, bridgeName(t, c.cluster)) {
		t.Fatalf("Vault is still attached to the cluster bridge: %v %v", attached, err)
	}
	return cut
}

// requireUnreachable requires that the encrypted object cannot be read and that
// both gateways serve what needs no key: the plain object and the listing. Only
// the trusted gateway reaches Vault at all. Its request rides the connection
// that RGW keeps to Vault, which libcurl's low-speed limit aborts.
func (c *kmsCase) requireUnreachable(t *testing.T) {
	t.Helper()
	started := time.Now()
	failed := c.s3(t, http.MethodGet, bucket+"/encrypted", nil, nil)
	harness.S3Require(t, failed, http.StatusInternalServerError)
	t.Logf("KMS unreachable: status=%d code=%s after %s", failed.Code, harness.S3ErrorCode(failed.Body), time.Since(started).Round(time.Millisecond))
	for _, client := range c.clients {
		read := harness.S3Do(t, c.ctx, client, "s3", http.MethodGet, bucket+"/plain", nil, nil)
		harness.S3Require(t, read, http.StatusOK)
		if !bytes.Equal(read.Body, c.plain) || c.identity(t, client) != c.object {
			t.Fatal("KMS disconnected: KMS-independent request failed")
		}
	}
}

// reconnectVault attaches Vault at its original address and waits until the
// encrypted object is answered. The first requests can still fail while RGW
// opens a new connection.
func (c *kmsCase) reconnectVault(t *testing.T, cut *fault.NetworkInterruption) {
	t.Helper()
	if err := cut.Restore(c.ctx); err != nil {
		t.Fatal(err)
	}
	address, err := c.vault.Container.ContainerIP(c.ctx)
	if err != nil || address != cut.OriginalAddress.String() {
		t.Fatalf("Vault reattached at %q, want %s: %v", address, cut.OriginalAddress, err)
	}
	started, attempts := time.Now(), 0
	waitStatus(t, c.ctx, func(ctx context.Context) harness.S3Response {
		attempts++
		return harness.S3Do(t, ctx, c.trusted, "s3", http.MethodGet, bucket+"/encrypted", nil, nil)
	}, http.StatusOK)
	t.Logf("KMS reconnect: first HTTP 200 after %s, %d attempts", time.Since(started).Round(time.Millisecond), attempts)
	// Docker publishes the ports again when the endpoint is reattached, so the
	// host port can differ. Vault.Do resolves it on every request.
	c.vault.Call(t, c.ctx, http.MethodGet, "/v1/tc/metadata/allowed", nil, http.StatusOK)
}

func waitStatus(t *testing.T, parent context.Context, probe func(context.Context) harness.S3Response, want int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 90*time.Second)
	defer cancel()
	for {
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
		response := probe(ctx)
		if err := ctx.Err(); err != nil {
			t.Fatal(err)
		}
		if response.Code == want {
			return
		}
		select {
		case <-ctx.Done():
			harness.S3Require(t, response, want)
			return
		case <-time.After(250 * time.Millisecond):
		}
	}
}

// deletePermittedBucket deletes an SSE-S3 bucket whose key RGW may delete, and
// removes the key if RGW left it behind.
func (c *kmsCase) deletePermittedBucket(t *testing.T, name string) keyDeletion {
	t.Helper()
	key := c.createEncryptedBucket(t, name)
	c.deleteBucket(t, name)
	got := keyDeletion{Audit: c.keyAudit(t, key)}
	state := c.vault.Do(t, c.ctx, http.MethodGet, "/v1/tctransit/keys/"+key, nil)
	var err error
	if got.Retained, err = transitKeyRetained(state.Code); err != nil {
		t.Fatal(err)
	}
	if got.Retained {
		requireDeletable(t, state.Body)
		c.removeKey(t, key)
	}
	c.requireControlKey(t)
	return got
}

// deleteDeniedBucket deletes an SSE-S3 bucket while Vault refuses to delete its
// key. RGW reports success and leaves the key behind. The key and its audit must
// not change for five seconds after the permission returned: the bucket that the
// key belonged to no longer exists.
func (c *kmsCase) deleteDeniedBucket(t *testing.T, name string) keyDeletion {
	t.Helper()
	key := c.createEncryptedBucket(t, name)
	c.permitKeyDeletion(t, false)
	c.deleteBucket(t, name)
	c.requireRetained(t, key)
	c.requireControlKey(t)
	got := keyDeletion{Retained: true, Audit: c.keyAudit(t, key)}
	c.permitKeyDeletion(t, true)
	for until := time.Now().Add(5 * time.Second); ; {
		final := !time.Now().Before(until)
		if c.keyAudit(t, key) != got.Audit {
			t.Fatal("Transit key audit changed after deletion permission returned")
		}
		c.requireRetained(t, key)
		if final {
			break
		}
		select {
		case <-c.ctx.Done():
			t.Fatal(c.ctx.Err())
		case <-time.After(min(time.Second, time.Until(until))):
		}
	}
	c.removeKey(t, key)
	c.requireControlKey(t)
	return got
}

// createEncryptedBucket creates a bucket with default SSE-S3 encryption, writes
// and reads one object without an encryption header, deletes the object and
// returns the bucket's Transit key, which Vault lists beside the control key.
func (c *kmsCase) createEncryptedBucket(t *testing.T, name string) string {
	t.Helper()
	harness.S3Require(t, c.s3(t, http.MethodPut, "/"+name, nil, nil), http.StatusOK)
	policy := []byte(`<ServerSideEncryptionConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Rule><ApplyServerSideEncryptionByDefault><SSEAlgorithm>AES256</SSEAlgorithm></ApplyServerSideEncryptionByDefault></Rule></ServerSideEncryptionConfiguration>`)
	harness.S3Require(t, c.s3(t, http.MethodPut, "/"+name+"?encryption", policy, nil), http.StatusOK)
	data := bytes.Repeat([]byte("sse-s3-default-encryption\n"), 4096)
	put := c.s3(t, http.MethodPut, "/"+name+"/object", data, nil)
	harness.S3Require(t, put, http.StatusOK)
	if put.Headers.Get("X-Amz-Server-Side-Encryption") != "AES256" {
		t.Fatal("bucket default encryption did not select SSE-S3")
	}
	read := c.s3(t, http.MethodGet, "/"+name+"/object", nil, nil)
	harness.S3Require(t, read, http.StatusOK)
	if !bytes.Equal(read.Body, data) || read.Headers.Get("X-Amz-Server-Side-Encryption") != "AES256" {
		t.Fatal("SSE-S3 read changed bytes or mode")
	}
	var stats struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(harness.RGWAdmin(t, c.ctx, c.gateway, "bucket", "stats", "--bucket", name), &stats) != nil || stats.ID == "" {
		t.Fatal("SSE-S3 bucket native identity unavailable")
	}
	var listed struct {
		Data struct {
			Keys []string `json:"keys"`
		} `json:"data"`
	}
	if json.Unmarshal(c.vault.Call(t, c.ctx, "LIST", "/v1/tctransit/keys", nil, http.StatusOK), &listed) != nil {
		t.Fatal("decode Transit key listing")
	}
	// The default key template is the bucket ID.
	want := []string{stats.ID, controlKey}
	slices.Sort(want)
	slices.Sort(listed.Data.Keys)
	if !slices.Equal(listed.Data.Keys, want) {
		t.Fatal("expected exactly the bucket ID and the control key")
	}
	harness.S3Require(t, c.s3(t, http.MethodDelete, "/"+name+"/object", nil, nil), http.StatusNoContent)
	return stats.ID
}

func (c *kmsCase) deleteBucket(t *testing.T, name string) {
	t.Helper()
	harness.S3Require(t, c.s3(t, http.MethodDelete, "/"+name, nil, nil), http.StatusNoContent)
	gone := c.s3(t, http.MethodGet, "/"+name+"?list-type=2", nil, nil)
	harness.S3Require(t, gone, http.StatusNotFound)
	if harness.S3ErrorCode(gone.Body) != "NoSuchBucket" {
		t.Fatal("deleted SSE-S3 bucket is still visible")
	}
}

// permitKeyDeletion grants RGW the Transit operations of SSE-S3, with or
// without deletion.
func (c *kmsCase) permitKeyDeletion(t *testing.T, permitted bool) {
	t.Helper()
	capabilities := `"create", "update", "read", "list"`
	if permitted {
		capabilities += `, "delete"`
	}
	c.vault.Call(t, c.ctx, http.MethodPut, "/v1/sys/policies/acl/"+sseS3Policy, map[string]any{"policy": `path "tctransit/*" { capabilities = [` + capabilities + `] }`}, http.StatusNoContent)
}

func (c *kmsCase) keyAudit(t *testing.T, key string) keyAudit {
	t.Helper()
	audit, err := parseKeyAudit(c.vault.Audit(t, c.ctx), "tctransit/keys/"+key)
	if err != nil {
		t.Fatal(err)
	}
	return audit
}

func (c *kmsCase) requireRetained(t *testing.T, key string) {
	t.Helper()
	requireDeletable(t, c.vault.Call(t, c.ctx, http.MethodGet, "/v1/tctransit/keys/"+key, nil, http.StatusOK))
}

func (c *kmsCase) requireControlKey(t *testing.T) {
	t.Helper()
	c.vault.Call(t, c.ctx, http.MethodGet, "/v1/tctransit/keys/"+controlKey, nil, http.StatusOK)
}

// removeKey removes a key that RGW left behind, as the KMS operator would.
func (c *kmsCase) removeKey(t *testing.T, key string) {
	t.Helper()
	path := "/v1/tctransit/keys/" + key
	c.vault.Call(t, c.ctx, http.MethodPost, path+"/config", map[string]any{"deletion_allowed": true}, http.StatusOK, http.StatusNoContent)
	c.vault.Call(t, c.ctx, http.MethodDelete, path, nil, http.StatusNoContent)
	c.vault.Call(t, c.ctx, http.MethodGet, path, nil, http.StatusNotFound)
}

func requireDeletable(t *testing.T, body []byte) {
	t.Helper()
	var key struct {
		Data struct {
			Allowed bool `json:"deletion_allowed"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &key) != nil || !key.Data.Allowed {
		t.Fatal("retained key was not marked deletable")
	}
}
