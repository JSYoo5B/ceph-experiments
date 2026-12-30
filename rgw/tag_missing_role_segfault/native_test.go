package tag_missing_role_segfault_test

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

const trustPolicy = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam:::user/nobody"]},"Action":["sts:AssumeRole"]}]}`

// TestTagMissingRole reports whether TagRole on a role that does not exist
// crashes the gateway when an administrator calls it.
func TestTagMissingRole(t *testing.T) {
	// Given an administrator that can tag an existing role, and a gateway that
	// refuses to tag a missing one for a user that differs only in the admin
	// flag.
	lab := harness.Start(t)
	admin := createAdmin(t, lab)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "caps", "add", "--access-key", lab.S3.AccessKey, "--caps", "roles=*")
	createRole(t, lab, admin, "tc-role")
	if r := tagRole(t, lab, admin, "tc-role"); r.Status != http.StatusOK {
		t.Fatalf("control not established: the administrator cannot tag an existing role: %+v", r)
	}
	if r := tagRole(t, lab, lab.S3, "tc-missing"); !r.noSuchRole() {
		t.Fatalf("control not established: a user without the admin flag got %+v for a missing role", r)
	}

	// When the administrator tags the missing role.
	r := tagRole(t, lab, admin, "tc-missing")

	// Then an affected gateway crashes on the role that it did not find, and a
	// fixed one answers that there is none and keeps serving.
	lab.Report(judge(r, readGateway(t, lab, r), tagRole(t, lab, admin, "tc-role")))
}

func createRole(t *testing.T, lab *harness.Lab, client harness.S3Client, name string) {
	t.Helper()
	if r := send(t, lab, client, "iam", url.Values{
		"Action": {"CreateRole"}, "RoleName": {name}, "AssumeRolePolicyDocument": {trustPolicy},
	}); r.Status != http.StatusOK {
		t.Fatalf("role %s was not created: %+v", name, r)
	}
}

func tagRole(t *testing.T, lab *harness.Lab, client harness.S3Client, name string) reply {
	t.Helper()
	return send(t, lab, client, "iam", url.Values{
		"Action": {"TagRole"}, "RoleName": {name}, "Tags.member.1.Key": {"team"}, "Tags.member.1.Value": {"storage"},
	})
}

// createAdmin creates a user with the admin flag and the capability to manage
// roles.
func createAdmin(t *testing.T, lab *harness.Lab) harness.S3Client {
	t.Helper()
	document := harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "create", "--uid", "tc-admin",
		"--display-name", "Administrator", "--admin", "--caps", "roles=*")
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	// The document has credentials, so it is not printed.
	if err := json.Unmarshal(document, &user); err != nil || len(user.Keys) != 1 {
		t.Fatalf("the administrator has %d key pairs (%v)", len(user.Keys), err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}

// send sends a signed POST with parameters to service. Unlike harness.S3Do it
// returns a lost connection.
func send(t *testing.T, lab *harness.Lab, client harness.S3Client, service string, parameters url.Values) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, http.MethodPost, client.Endpoint+"/?"+parameters.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Sign(request, client, nil, time.Now(), service)
	response, err := client.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s: %v", parameters.Get("Action"), err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body)}
	t.Logf("%s: %+v", parameters.Get("Action"), r)
	return r
}

// readGateway reads the state and the log of the gateway. radosgw is the first
// process of its container, so the container stops with it. After a lost
// connection it gets a minute to write its report and end.
func readGateway(t *testing.T, lab *harness.Lab, r reply) gateway {
	t.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && r.Lost && state.Running && time.Now().Before(deadline); {
		time.Sleep(time.Second)
		state, err = lab.Gateway.State(lab.Ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	g := gateway{Running: state.Running, Crash: crashReport(string(log))}
	t.Logf("gateway running %t, exit code %d, crash report:\n%s", g.Running, state.ExitCode, g.Crash)
	return g
}
