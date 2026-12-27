package harness

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/md5"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// RGWTestAuthority is a private CA that issues gateway certificates.
type RGWTestAuthority struct {
	key         *ecdsa.PrivateKey
	certificate *x509.Certificate
	// PEM is the CA certificate, Roots the pool that trusts only it.
	PEM   []byte
	Roots *x509.CertPool
}

func NewRGWTestAuthority(t *testing.T) *RGWTestAuthority {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	template := &x509.Certificate{SerialNumber: RGWTestSerial(t), Subject: pkix.Name{CommonName: "Testcontainers fixture CA"}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certificate, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	authority := &RGWTestAuthority{key: key, certificate: certificate, PEM: pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), Roots: x509.NewCertPool()}
	authority.Roots.AddCert(certificate)
	return authority
}

// RGWTestCertificate returns a gateway certificate of a new CA and the pool
// that trusts that CA only.
func RGWTestCertificate(t *testing.T) (*rgw.TLSConfig, *x509.CertPool) {
	t.Helper()
	authority := NewRGWTestAuthority(t)
	return authority.Issue(t), authority.Roots
}

// Issue returns a new leaf certificate for localhost, 127.0.0.1 and ::1 with
// its own key, followed by the CA certificate in the chain.
func (a *RGWTestAuthority) Issue(t *testing.T) *rgw.TLSConfig {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	leaf := &x509.Certificate{SerialNumber: RGWTestSerial(t), Subject: pkix.Name{CommonName: "localhost"}, DNSNames: []string{"localhost"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("::1")}, NotBefore: now.Add(-time.Minute), NotAfter: now.Add(time.Hour), BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, leaf, a.certificate, &key.PublicKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	private, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	chain := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), a.PEM...)
	return &rgw.TLSConfig{CertificatePEM: chain, PrivateKeyPEM: pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})}
}

func RGWTestSerial(t *testing.T) *big.Int {
	t.Helper()
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		t.Fatal(err)
	}
	return serial
}

// RGWMultipartClient verifies the gateway against the fixture CA, including
// after a placement change has restarted the gateway on a new host port.
func RGWMultipartClient(t *testing.T, ctx context.Context, g *rgw.Gateway, roots *x509.CertPool) S3HTTPClient {
	t.Helper()
	endpoint, err := g.S3SecureEndpoint(ctx)
	if err != nil {
		t.Fatal(err)
	}
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	return S3HTTPClient{Endpoint: endpoint, AccessKey: g.AccessKey, SecretKey: g.SecretKey, Region: g.Region, HTTP: &http.Client{Transport: transport, Timeout: 30 * time.Second}}
}

// SSECKey is a customer key of the test. Only its headers leave the test;
// nothing logs them.
type SSECKey struct{ raw []byte }

func NewSSECKey(t *testing.T) SSECKey {
	t.Helper()
	k := SSECKey{raw: make([]byte, 32)}
	if _, err := rand.Read(k.raw); err != nil {
		t.Fatal(err)
	}
	return k
}

// Headers returns the SSE-C request headers with key k; copy-source
// variants are not needed by the case.
func (k SSECKey) Headers() http.Header {
	digest := md5.Sum(k.raw)
	h := http.Header{}
	h.Set("X-Amz-Server-Side-Encryption-Customer-Algorithm", "AES256")
	h.Set("X-Amz-Server-Side-Encryption-Customer-Key", base64.StdEncoding.EncodeToString(k.raw))
	h.Set("X-Amz-Server-Side-Encryption-Customer-Key-Md5", base64.StdEncoding.EncodeToString(digest[:]))
	return h
}
