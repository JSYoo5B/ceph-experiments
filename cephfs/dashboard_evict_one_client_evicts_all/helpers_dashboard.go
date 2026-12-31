package dashboard_evict_one_client_evicts_all

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	_ "embed"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/dashboard"
)

// accessFile has the URL and the account of the Dashboard in the client container.
const accessFile = "/tmp/dashboard.json"

// evictProgram logs in, lists the clients and evicts one, all with requests to the API.
//
//go:embed evict_through_dashboard.py
var evictProgram string

// startDashboard starts the Dashboard with an administrator and leaves its access data in
// the client container.
func startDashboard(lab *harness.Lab) {
	lab.T.Helper()
	d, err := dashboard.Start(lab.Ctx, lab.Cluster, dashboard.Config{Role: "administrator", TLS: newCertificate(lab.T)})
	if err != nil {
		lab.T.Fatal(err)
	}
	url, err := d.Endpoint(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	username, password := d.Credentials()
	access, err := json.Marshal(map[string]string{"url": url, "username": username, "password": password})
	if err != nil {
		lab.T.Fatal(err)
	}
	if err := lab.Client.CopyToContainer(lab.Ctx, access, accessFile, 0o600); err != nil {
		lab.T.Fatal(err)
	}
}

func newCertificate(t *testing.T) dashboard.TLSConfig {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tc-dashboard"}, DNSNames: []string{"tc-dashboard"},
		NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return dashboard.TLSConfig{
		CertificatePEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		PrivateKeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}),
	}
}

// evictThroughDashboard evicts a client and returns the clients that the Dashboard listed
// before.
func evictThroughDashboard(lab *harness.Lab, client int) []int {
	lab.T.Helper()
	return harness.Decode[[]int](lab.T, lab.Python(evictProgram, lab.FS.FilesystemName, fmt.Sprint(client), accessFile))
}

func requireListed(t *testing.T, listed []int, clients ...int) {
	t.Helper()
	for _, client := range clients {
		if !slices.Contains(listed, client) {
			t.Fatalf("condition not established: the Dashboard lists the clients %v, want %v", listed, clients)
		}
	}
}
