package sts_web_identity_alg_none_accepted_test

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
	"encoding/xml"
	"fmt"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const (
	object   = "/tc-bucket/object"
	audience = "tc-audience"
	subject  = "tc-subject"
)

// TestUnsignedToken reports whether a token without a signature gives credentials.
func TestUnsignedToken(t *testing.T) {
	// Given a role for one subject of a provider. A signed token gives its credentials, and
	// one with a wrong signature does not.
	lab := harness.Start(t)
	owner := createOwner(t, lab)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, owner, "s3", http.MethodPut, "/tc-bucket", nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, owner, "s3", http.MethodPut, object, []byte("data"), nil), http.StatusOK)
	provider := startProvider(t, lab)
	role := createRole(t, lab, owner, provider)
	signed := provider.token(t, "RS256", subject)
	if a := assume(t, lab, role, signed); a != accepted {
		t.Fatalf("control not established: a signed token: %+v", a)
	}
	other := provider.token(t, "RS256", "tc-other")
	forged := signed[:strings.LastIndex(signed, ".")] + other[strings.LastIndex(other, "."):]
	if a := assume(t, lab, role, forged); a != refused {
		t.Fatalf("control not established: a token with a wrong signature: %+v", a)
	}

	// When the token names the algorithm none and has no signature.
	a := assume(t, lab, role, provider.token(t, "none", subject))

	// Then an affected gateway gives credentials that read the object, and a fixed one
	// refuses the token.
	lab.Report(judge(a))
}

// createOwner creates a user that may register a provider.
func createOwner(t *testing.T, lab *harness.Lab) harness.S3Client {
	t.Helper()
	user, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: "tc-owner", DisplayName: "Owner"})
	if err != nil {
		t.Fatal(err)
	}
	// Squid before 19.2.3 asks for the capability of the roles to register a provider.
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "caps", "add", "--uid", "tc-owner", "--caps", "oidc-provider=*;roles=*")
	client := lab.S3
	if client.AccessKey, client.SecretKey, err = user.CreationKey().Credentials(); err != nil {
		t.Fatal(err)
	}
	return client
}

// provider is an OpenID Connect provider with the address issuer.
type provider struct {
	issuer, thumbprint string
	key                *rsa.PrivateKey
}

// startProvider creates a key with a certificate and serves the documents that announce it.
func startProvider(t *testing.T, lab *harness.Lab) provider {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "tc-provider"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
	}
	certificate, err := x509.CreateCertificate(rand.Reader, template, template, key.Public(), key)
	if err != nil {
		t.Fatal(err)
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
			t.Fatal(err)
		}
		if err := lab.Client.CopyToContainer(lab.Ctx, data, "/tmp/provider/"+name, 0o644); err != nil {
			t.Fatal(err)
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

// createRole registers the provider and creates a role for the subject that may read the
// bucket. It returns the ARN of the role.
func createRole(t *testing.T, lab *harness.Lab, owner harness.S3Client, p provider) string {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, owner, "iam", http.MethodPost, "/?"+url.Values{
		"Action": {"CreateOpenIDConnectProvider"}, "Url": {p.issuer},
		"ClientIDList.member.1": {audience}, "ThumbprintList.member.1": {p.thumbprint},
	}.Encode(), nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var registered struct {
		ARN string `xml:"CreateOpenIDConnectProviderResult>OpenIDConnectProviderArn"`
	}
	if err := xml.Unmarshal(r.Body, &registered); err != nil || registered.ARN == "" {
		t.Fatalf("the provider has no ARN (%v): %s", err, r.Body)
	}
	role, err := lab.Gateway.CreateRole(lab.Ctx, rgw.RoleConfig{
		Name:        "tc-role",
		TrustPolicy: fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Federated":[%q]},"Action":["sts:AssumeRoleWithWebIdentity"],"Condition":{"StringEquals":{%q:%q}}}]}`, registered.ARN, strings.TrimPrefix(p.issuer, "http://")+":sub", subject),
		Policies:    []rgw.RolePolicy{{Name: "read", Document: `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:GetObject"],"Resource":["arn:aws:s3:::tc-bucket/*"]}]}`}},
	})
	if err != nil {
		t.Fatal(err)
	}
	arn, err := role.ARN()
	if err != nil {
		t.Fatal(err)
	}
	return arn
}

// assume asks for the credentials of the role with a token and reads the object with them.
func assume(t *testing.T, lab *harness.Lab, role, token string) answer {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+"/?"+url.Values{
		"Action": {"AssumeRoleWithWebIdentity"}, "RoleArn": {role}, "RoleSessionName": {"tc"}, "WebIdentityToken": {token},
	}.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	r := harness.HTTPDo(t, lab.S3.HTTP, request)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		t.Logf("the answer to the token: %d %s", r.Code, harness.S3ErrorCode(r.Body))
		return a
	}
	var assumed struct {
		Credentials struct {
			AccessKey string `xml:"AccessKeyId"`
			SecretKey string `xml:"SecretAccessKey"`
			Session   string `xml:"SessionToken"`
		} `xml:"AssumeRoleWithWebIdentityResult>Credentials"`
	}
	// The document has credentials, so it is not printed.
	if err := xml.Unmarshal(r.Body, &assumed); err != nil || assumed.Credentials.Session == "" {
		t.Fatalf("the answer to the token has no credentials (%v)", err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = assumed.Credentials.AccessKey, assumed.Credentials.SecretKey
	read := harness.S3Do(t, lab.Ctx, client, "s3", http.MethodGet, object, nil, http.Header{"X-Amz-Security-Token": {assumed.Credentials.Session}})
	a.Read = read.Code
	t.Logf("the answer to the token: %+v", a)
	return a
}
