package dashboard_evict_one_client_evicts_all_test

import (
	"context"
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

const statesFile, accessFile = "/tmp/states.json", "/tmp/dashboard.json"

//go:embed clients.py
var clientsProgram string

//go:embed evict.py
var evictProgram string

// TestEvictOneClient reports whether the eviction of one client through the
// Dashboard evicts all clients.
func TestEvictOneClient(t *testing.T) {
	// Given a filesystem with two clients that write. The eviction of one of them
	// with the CLI leaves the other one.
	lab := harness.Start(t)
	startDashboard(t, lab)
	pair := startClients(t, lab)
	lab.Exec("ceph", "tell", "mds."+lab.FS.FilesystemName+":0", "client", "evict", fmt.Sprintf("id=%d", pair[0].ID))
	if after := observe(t, lab, pair); after != (outcome{Other: whole}) {
		t.Fatalf("control not established: the eviction with the CLI: %+v", after)
	}

	// When one of two clients is evicted through the Dashboard.
	pair = startClients(t, lab)
	listed := harness.Decode[[]int](t, lab.Python(evictProgram, lab.FS.FilesystemName, fmt.Sprint(pair[0].ID), accessFile))
	if !slices.Contains(listed, pair[0].ID) || !slices.Contains(listed, pair[1].ID) {
		t.Fatalf("condition not established: the Dashboard lists the clients %v, want %v", listed, pair)
	}

	// Then an affected Dashboard evicts both, because the MDS does not know the
	// name of its parameter, and a fixed one only the chosen one.
	lab.Report(judge(observe(t, lab, pair)))
}

// startDashboard starts the Dashboard with an administrator and leaves its access
// data in the client container.
func startDashboard(t *testing.T, lab *harness.Lab) {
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
	d, err := dashboard.Start(lab.Ctx, lab.Cluster, dashboard.Config{Role: "administrator", TLS: dashboard.TLSConfig{
		CertificatePEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		PrivateKeyPEM:  pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}),
	}})
	if err != nil {
		t.Fatal(err)
	}
	url, err := d.Endpoint(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	username, password := d.Credentials()
	access, err := json.Marshal(map[string]string{"url": url, "username": username, "password": password})
	if err != nil {
		t.Fatal(err)
	}
	if err := lab.Client.CopyToContainer(lab.Ctx, access, accessFile, 0o600); err != nil {
		t.Fatal(err)
	}
}

// startClients ends the clients that run, starts two new ones and waits until both
// write.
func startClients(t *testing.T, lab *harness.Lab) []client {
	t.Helper()
	lab.Exec("sh", "-c", "[ ! -e /tmp/clients.pid ] || kill -9 $(cat /tmp/clients.pid); rm -f "+statesFile)
	lab.Exec("sh", "-c", `nohup python3 -c "$0" "$1" "$2" >/tmp/clients.out 2>&1 & echo $! > /tmp/clients.pid`, clientsProgram, lab.FS.FilesystemName, statesFile)
	polled, err := harness.Poll(lab.Ctx, time.Minute, 15*time.Second, time.Second, func(ctx context.Context) ([]client, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "cat", statesFile)
		if err != nil || code != 0 {
			return nil, false, err
		}
		pair := harness.Decode[[]client](t, string(out))
		return pair, len(pair) == 2 && pair[0].Writes && pair[1].Writes, nil
	})
	if err != nil {
		t.Fatalf("condition not established: two clients that write: %v", err)
	}
	t.Logf("clients: %+v", polled.Value)
	return polled.Value
}

// observe gives the clients time to notice an eviction and reads what became of
// them.
func observe(t *testing.T, lab *harness.Lab, pair []client) outcome {
	t.Helper()
	time.Sleep(20 * time.Second)
	sessions := harness.Decode[[]struct {
		ID int `json:"id"`
	}](t, lab.Exec("sh", "-c", "ceph tell mds."+lab.FS.FilesystemName+":0 session ls --format json 2>/dev/null"))
	states := harness.Decode[[]client](t, lab.Exec("cat", statesFile))
	var fates [2]fate
	for i, c := range pair {
		for _, s := range sessions {
			fates[i].Session = fates[i].Session || s.ID == c.ID
		}
		for _, s := range states {
			fates[i].Writes = fates[i].Writes || s.ID == c.ID && s.Writes
		}
	}
	o := outcome{Chosen: fates[0], Other: fates[1]}
	t.Logf("after the eviction of client %d: %+v", pair[0].ID, o)
	return o
}
