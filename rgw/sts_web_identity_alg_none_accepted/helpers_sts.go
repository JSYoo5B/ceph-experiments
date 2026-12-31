package sts_web_identity_alg_none_accepted

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const object = "/tc-bucket/object"

// createOwner creates a user that may register a provider.
func createOwner(lab *harness.Lab) harness.S3Client {
	lab.T.Helper()
	user, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: "tc-owner", DisplayName: "Owner"})
	if err != nil {
		lab.T.Fatal(err)
	}
	// Squid before 19.2.3 asks for the capability of the roles to register a provider.
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "caps", "add", "--uid", "tc-owner", "--caps", "oidc-provider=*;roles=*")
	client := lab.S3
	if client.AccessKey, client.SecretKey, err = user.CreationKey().Credentials(); err != nil {
		lab.T.Fatal(err)
	}
	return client
}

func putObject(lab *harness.Lab, owner harness.S3Client) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, owner, "s3", http.MethodPut, "/tc-bucket", nil, nil), http.StatusOK)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, owner, "s3", http.MethodPut, object, []byte("data"), nil), http.StatusOK)
}

// createRole registers the provider and creates a role for the subject that may read the
// bucket. It returns the ARN of the role.
func createRole(lab *harness.Lab, owner harness.S3Client, p provider, subject string) string {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, owner, "iam", http.MethodPost, "/?"+url.Values{
		"Action": {"CreateOpenIDConnectProvider"}, "Url": {p.issuer},
		"ClientIDList.member.1": {audience}, "ThumbprintList.member.1": {p.thumbprint},
	}.Encode(), nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var registered struct {
		ARN string `xml:"CreateOpenIDConnectProviderResult>OpenIDConnectProviderArn"`
	}
	if err := xml.Unmarshal(r.Body, &registered); err != nil || registered.ARN == "" {
		lab.T.Fatalf("the provider has no ARN (%v): %s", err, r.Body)
	}
	role, err := lab.Gateway.CreateRole(lab.Ctx, rgw.RoleConfig{
		Name:        "tc-role",
		TrustPolicy: fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"Federated":[%q]},"Action":["sts:AssumeRoleWithWebIdentity"],"Condition":{"StringEquals":{%q:%q}}}]}`, registered.ARN, strings.TrimPrefix(p.issuer, "http://")+":sub", subject),
		Policies:    []rgw.RolePolicy{{Name: "read", Document: `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Action":["s3:GetObject"],"Resource":["arn:aws:s3:::tc-bucket/*"]}]}`}},
	})
	if err != nil {
		lab.T.Fatal(err)
	}
	arn, err := role.ARN()
	if err != nil {
		lab.T.Fatal(err)
	}
	return arn
}

// answer is the status for a token, and the status of a read with the credentials if there
// are any.
type answer struct {
	Status, Read int
}

var (
	accepted = answer{Status: http.StatusOK, Read: http.StatusOK}
	refused  = answer{Status: http.StatusForbidden}
)

// assumeAndRead asks for the credentials of the role with a token and reads the object with them.
func assumeAndRead(lab *harness.Lab, role, token string) answer {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, lab.S3.Endpoint+"/?"+url.Values{
		"Action": {"AssumeRoleWithWebIdentity"}, "RoleArn": {role}, "RoleSessionName": {"tc"}, "WebIdentityToken": {token},
	}.Encode(), nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	r := harness.HTTPDo(lab.T, lab.S3.HTTP, request)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		lab.T.Logf("the answer to the token: %d %s", r.Code, harness.S3ErrorCode(r.Body))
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
		lab.T.Fatalf("the answer to the token has no credentials (%v)", err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = assumed.Credentials.AccessKey, assumed.Credentials.SecretKey
	read := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodGet, object, nil, http.Header{"X-Amz-Security-Token": {assumed.Credentials.Session}})
	a.Read = read.Code
	lab.T.Logf("the answer to the token: %+v", a)
	return a
}

func requireAnswer(t *testing.T, token string, got, want answer) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: %s: %+v, want %+v", token, got, want)
	}
}
