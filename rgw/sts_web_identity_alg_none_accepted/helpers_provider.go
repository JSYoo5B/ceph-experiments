package sts_web_identity_alg_none_accepted

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const audience = "tc-audience"

// provider is an OpenID Connect provider with the address issuer.
type provider struct {
	issuer, thumbprint string
	key                *rsa.PrivateKey
}

// startProvider creates a key with a certificate and serves the documents that announce it.
func startProvider(lab *harness.Lab) provider {
	lab.T.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		lab.T.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tc-provider"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
	}
	certificate, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		lab.T.Fatal(err)
	}
	p := provider{
		issuer:     "http://" + strings.Fields(lab.Exec("hostname", "-i"))[0] + ":8181",
		thumbprint: fmt.Sprintf("%x", sha1.Sum(certificate)), key: key,
	}
	lab.Exec("mkdir", "-p", "/tmp/provider/.well-known")
	for name, document := range map[string]any{
		".well-known/openid-configuration": map[string]any{"issuer": p.issuer, "jwks_uri": p.issuer + "/keys"},
		"keys": map[string]any{"keys": []any{map[string]any{
			"kty": "RSA", "use": "sig", "alg": "RS256", "kid": "tc", "x5c": []string{base64.StdEncoding.EncodeToString(certificate)},
		}}},
	} {
		data, err := json.Marshal(document)
		if err != nil {
			lab.T.Fatal(err)
		}
		if err := lab.Client.CopyToContainer(lab.Ctx, data, "/tmp/provider/"+name, 0o644); err != nil {
			lab.T.Fatal(err)
		}
	}
	lab.Exec("sh", "-c", "cd /tmp/provider && nohup python3 -m http.server 8181 >/tmp/provider.out 2>&1 &")
	lab.Exec("curl", "-sf", "--retry", "30", "--retry-delay", "1", "--retry-connrefused", "-o", "/dev/null", p.issuer+"/keys")
	return p
}

// token returns a token of the provider for a user. The algorithm is RS256, or none for a
// token without a signature.
func (p provider) token(t *testing.T, algorithm, user string) string {
	t.Helper()
	encode := base64.RawURLEncoding.EncodeToString
	header, err := json.Marshal(map[string]string{"alg": algorithm, "typ": "JWT", "kid": "tc"})
	if err != nil {
		t.Fatal(err)
	}
	claims, err := json.Marshal(map[string]any{
		"iss": p.issuer, "aud": audience, "sub": user,
		"iat": time.Now().Add(-time.Minute).Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	content := encode(header) + "." + encode(claims)
	if algorithm == "none" {
		return content + "."
	}
	digest := sha256.Sum256([]byte(content))
	signature, err := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	return content + "." + encode(signature)
}

// replaceSignature returns the token with the signature of another one.
func replaceSignature(token, other string) string {
	return token[:strings.LastIndex(token, ".")] + other[strings.LastIndex(other, "."):]
}
