package sts_assume_missing_role_by_admin_crashes

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// createAdmin creates a user with the admin flag and the capability to manage roles.
func createAdmin(lab *harness.Lab) harness.S3Client {
	lab.T.Helper()
	document := harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "user", "create", "--uid", "tc-admin",
		"--display-name", "Administrator", "--admin", "--caps", "roles=*")
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(document, &user); err != nil || len(user.Keys) != 1 {
		lab.T.Fatalf("the administrator has %d key pairs (%v)", len(user.Keys), err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}

// createRole creates a role that every user may assume.
func createRole(lab *harness.Lab, client harness.S3Client, name string) {
	lab.T.Helper()
	if r := send(lab, client, "iam", url.Values{
		"Action": {"CreateRole"}, "RoleName": {name},
		"AssumeRolePolicyDocument": {`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["*"]},"Action":["sts:AssumeRole"]}]}`},
	}); r.Status != http.StatusOK {
		lab.T.Fatalf("role %s was not created: %+v", name, r)
	}
}

func assumeRole(lab *harness.Lab, client harness.S3Client, name string) reply {
	lab.T.Helper()
	return send(lab, client, "sts", url.Values{
		"Action": {"AssumeRole"}, "RoleArn": {"arn:aws:iam:::role/" + name}, "RoleSessionName": {"tc"},
	})
}

// reply is the answer to a request, or Lost if the connection ended without one.
type reply struct {
	Status int
	Code   string
	Lost   bool
}

var (
	assumed    = reply{Status: http.StatusOK}
	noSuchRole = reply{Status: http.StatusNotFound, Code: "NoSuchEntity"}
)

// send sends a signed POST with parameters to service. Unlike harness.S3Do it returns a lost
// connection.
func send(lab *harness.Lab, client harness.S3Client, service string, parameters url.Values) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, client.Endpoint+"/?"+parameters.Encode(), nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(request, client, nil, time.Now(), service)
	response, err := client.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s: %v", parameters.Get("Action"), err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body)}
	lab.T.Logf("%s: %+v", parameters.Get("Action"), r)
	return r
}

func requireAssumed(t *testing.T, r reply) {
	t.Helper()
	if r != assumed {
		t.Fatalf("control not established: the administrator cannot assume an existing role: %+v", r)
	}
}

func requireRefused(t *testing.T, r reply, g gateway, next reply) {
	t.Helper()
	if r != noSuchRole || !g.healthy() || next != assumed {
		t.Fatalf("control not established: an ordinary user got %+v for a missing role, then %+v, next request %+v", r, g, next)
	}
}
