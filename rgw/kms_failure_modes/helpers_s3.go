package kms_failure_modes

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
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
	// The files that setup.yaml names. The two encryption modes take separate
	// tokens: SSE-KMS reads one KV-v2 key, SSE-S3 manages Transit keys. The CA
	// file serves both.
	kmsTokenFile   = "/tc/kms-token"
	sseS3TokenFile = "/tc/sse-s3-token"
	vaultCAFile    = "/tc/vault-ca.pem"
)

var (
	encrypted = bytes.Repeat([]byte("external-kms-known-bytes\n"), 8192)
	plain     = []byte("object without server-side encryption")
)

// gateways are the two gateways with a client of one user for each.
type gateways struct {
	// gateway is the one that trusts the CA of Vault. trusted is its client.
	gateway          *rgw.Gateway
	trusted, wrongCA harness.S3Client
}

// startGateways starts both gateways and creates the user. Every gateway reads
// the Ceph options of setup.yaml. What differs is the content of the files at those
// paths: the second one trusts an unrelated CA for the requests to Vault. The certificate
// for S3 clients is the same for both.
func startGateways(lab *harness.Lab, vault *kmsVault, kmsToken, sseS3Token string) *gateways {
	lab.T.Helper()
	material, roots := harness.TLSCertificate(lab.T)
	start := func(name string, trust []byte) *rgw.Gateway {
		file := func(path string, content []byte) testcontainers.ContainerFile {
			return testcontainers.ContainerFile{Reader: bytes.NewReader(content), ContainerFilePath: path, FileMode: 0o600}
		}
		return lab.StartGateway(rgw.Config{Name: name, TLS: material, SkipUserCreation: true}, testcontainers.WithFiles(
			file(kmsTokenFile, []byte(kmsToken)), file(sseS3TokenFile, []byte(sseS3Token)), file(vaultCAFile, trust)))
	}
	unrelated, _ := harness.TLSCertificate(lab.T)
	trusted, wrongCA := start("kms-trusted", vault.CA), start("kms-wrong-ca", unrelated.CertificatePEM)
	user, err := trusted.CreateUser(lab.Ctx, rgw.UserConfig{ID: "tc-kms-owner"})
	if err != nil {
		lab.T.Fatal(err)
	}
	access, secret, err := user.CreationKey().Credentials()
	if err != nil {
		lab.T.Fatal(err)
	}
	client := func(gateway *rgw.Gateway) harness.S3Client {
		c := secureClient(lab, gateway, roots)
		c.AccessKey, c.SecretKey = access, secret
		return c
	}
	return &gateways{gateway: trusted, trusted: client(trusted), wrongCA: client(wrongCA)}
}

// secureClient returns a client without credentials for the HTTPS endpoint of
// gateway.
func secureClient(lab *harness.Lab, gateway *rgw.Gateway, roots *x509.CertPool) harness.S3Client {
	lab.T.Helper()
	endpoint, err := gateway.S3SecureEndpoint(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	transport := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
	return harness.S3Client{Endpoint: endpoint, Region: gateway.Region, HTTP: &http.Client{Transport: transport, Timeout: s3Timeout}}
}

// replaceKMSToken puts a new token into the running gateway. RGW reads the token
// file on every Vault request, so replacing it at the same path with the same
// mode is enough.
func replaceKMSToken(lab *harness.Lab, g *gateways, token string) {
	lab.T.Helper()
	if err := g.gateway.CopyToContainer(lab.Ctx, []byte(token), kmsTokenFile+".next", 0o600); err != nil {
		lab.T.Fatal("stage replacement token")
	}
	code, _, err := g.gateway.Exec(lab.Ctx, []string{"mv", kmsTokenFile + ".next", kmsTokenFile}, tcexec.Multiplexed())
	if err != nil || code != 0 {
		lab.T.Fatalf("replace token file: exit=%d", code)
	}
}

func (g *gateways) s3(lab *harness.Lab, method, path string, payload []byte, headers http.Header) harness.S3Response {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, g.trusted, "s3", method, path, payload, headers)
}

// listedObject is an object in the listing of its bucket.
type listedObject struct {
	Key  string `xml:"Key"`
	ETag string `xml:"ETag"`
	Size int64  `xml:"Size"`
}

// storeObjects writes an SSE-KMS object with the key kmsKey and one without encryption. It
// returns the listing of the first one. Both go away with the cluster.
func storeObjects(lab *harness.Lab, g *gateways) listedObject {
	t := lab.T
	t.Helper()
	harness.S3Require(t, g.s3(lab, http.MethodPut, bucket, nil, nil), http.StatusOK)
	put := g.s3(lab, http.MethodPut, bucket+"/encrypted", encrypted, http.Header{"X-Amz-Server-Side-Encryption": {"aws:kms"}, "X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id": {kmsKey}})
	harness.S3Require(t, put, http.StatusOK)
	if put.Headers.Get("X-Amz-Server-Side-Encryption") != "aws:kms" || put.Headers.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id") != kmsKey {
		t.Fatal("SSE-KMS response lacks the selected mode and key")
	}
	harness.S3Require(t, g.s3(lab, http.MethodPut, bucket+"/plain", plain, nil), http.StatusOK)
	return listEncrypted(lab, g.trusted)
}

// listEncrypted reads the listing of the encrypted object.
func listEncrypted(lab *harness.Lab, client harness.S3Client) listedObject {
	lab.T.Helper()
	response := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodGet, bucket+"?list-type=2&prefix=encrypted", nil, nil)
	harness.S3Require(lab.T, response, http.StatusOK)
	var listing struct {
		Contents []listedObject `xml:"Contents"`
	}
	if xml.Unmarshal(response.Body, &listing) != nil || len(listing.Contents) != 1 || listing.Contents[0].Key != "encrypted" || listing.Contents[0].ETag == "" || listing.Contents[0].Size != int64(len(encrypted)) {
		lab.T.Fatal("the bucket does not list the encrypted object")
	}
	return listing.Contents[0]
}

func requireListed(lab *harness.Lab, client harness.S3Client, want listedObject) {
	lab.T.Helper()
	if got := listEncrypted(lab, client); got != want {
		lab.T.Fatalf("the listing of the encrypted object has changed: %+v, before %+v", got, want)
	}
}

// answer is the answer to a read of the encrypted object. Intact tells whether it has the
// data and reports SSE-KMS.
type answer struct {
	Status int
	Code   string
	Intact bool
}

// readEncrypted reads the encrypted object through the gateway that trusts Vault. The
// bucket must still list it as before, also if the read fails. The request to Vault uses
// the connection that RGW keeps, so without Vault it takes until the low-speed limit of
// libcurl.
func readEncrypted(lab *harness.Lab, g *gateways, listed listedObject) answer {
	lab.T.Helper()
	started := time.Now()
	read := g.s3(lab, http.MethodGet, bucket+"/encrypted", nil, nil)
	a := answer{Status: read.Code, Intact: bytes.Equal(read.Body, encrypted) && read.Headers.Get("X-Amz-Server-Side-Encryption") == "aws:kms"}
	if read.Code != http.StatusOK {
		a.Code = harness.S3ErrorCode(read.Body)
	}
	lab.T.Logf("read of the encrypted object: %+v after %s", a, time.Since(started).Round(time.Millisecond))
	requireListed(lab, g.trusted, listed)
	return a
}

func requireIntact(t *testing.T, a answer) {
	t.Helper()
	if a.Status != http.StatusOK || !a.Intact {
		t.Fatalf("a read of the encrypted object with access to its key: %+v", a)
	}
}

// anyCode stands for an error code that the test does not check.
const anyCode = ""

func requireFailure(t *testing.T, a answer, status int, code string) {
	t.Helper()
	if a.Status != status || code != anyCode && a.Code != code {
		t.Fatalf("a read of the encrypted object without access to its key: %+v, want the status %d %s", a, status, code)
	}
}

// requirePlainReads requires that a gateway serves what needs no key: the plain object and
// the listing.
func requirePlainReads(lab *harness.Lab, client harness.S3Client, listed listedObject) {
	lab.T.Helper()
	read := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodGet, bucket+"/plain", nil, nil)
	harness.S3Require(lab.T, read, http.StatusOK)
	if !bytes.Equal(read.Body, plain) {
		lab.T.Fatal("control not established: the plain object has other data")
	}
	requireListed(lab, client, listed)
}

// createEncryptedBucket creates a bucket with default SSE-S3 encryption, writes
// and reads one object without an encryption header, deletes the object and
// returns the bucket's Transit key, which Vault lists beside the control key.
func createEncryptedBucket(lab *harness.Lab, vault *kmsVault, g *gateways, name string) string {
	t := lab.T
	t.Helper()
	harness.S3Require(t, g.s3(lab, http.MethodPut, "/"+name, nil, nil), http.StatusOK)
	policy := []byte(`<ServerSideEncryptionConfiguration xmlns="http://s3.amazonaws.com/doc/2006-03-01/"><Rule><ApplyServerSideEncryptionByDefault><SSEAlgorithm>AES256</SSEAlgorithm></ApplyServerSideEncryptionByDefault></Rule></ServerSideEncryptionConfiguration>`)
	harness.S3Require(t, g.s3(lab, http.MethodPut, "/"+name+"?encryption", policy, nil), http.StatusOK)
	data := bytes.Repeat([]byte("sse-s3-default-encryption\n"), 4096)
	put := g.s3(lab, http.MethodPut, "/"+name+"/object", data, nil)
	harness.S3Require(t, put, http.StatusOK)
	if put.Headers.Get("X-Amz-Server-Side-Encryption") != "AES256" {
		t.Fatal("bucket default encryption did not select SSE-S3")
	}
	read := g.s3(lab, http.MethodGet, "/"+name+"/object", nil, nil)
	harness.S3Require(t, read, http.StatusOK)
	if !bytes.Equal(read.Body, data) || read.Headers.Get("X-Amz-Server-Side-Encryption") != "AES256" {
		t.Fatal("SSE-S3 read changed bytes or mode")
	}
	var stats struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(harness.RGWAdmin(t, lab.Ctx, g.gateway, "bucket", "stats", "--bucket", name), &stats) != nil || stats.ID == "" {
		t.Fatal("bucket stats have no bucket ID")
	}
	// The default key template is the bucket ID.
	vault.requireOnlyKey(lab, stats.ID)
	harness.S3Require(t, g.s3(lab, http.MethodDelete, "/"+name+"/object", nil, nil), http.StatusNoContent)
	return stats.ID
}

// deleteBucket deletes an empty bucket and requires that it is gone.
func deleteBucket(lab *harness.Lab, g *gateways, name string) {
	lab.T.Helper()
	harness.S3Require(lab.T, g.s3(lab, http.MethodDelete, "/"+name, nil, nil), http.StatusNoContent)
	gone := g.s3(lab, http.MethodGet, "/"+name+"?list-type=2", nil, nil)
	harness.S3Require(lab.T, gone, http.StatusNotFound)
	if harness.S3ErrorCode(gone.Body) != "NoSuchBucket" {
		lab.T.Fatal("deleted SSE-S3 bucket is still visible")
	}
}
