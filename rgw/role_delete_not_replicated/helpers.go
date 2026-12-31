package role_delete_not_replicated

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// trust lets the user tc-caller assume a role.
const trust = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam:::user/tc-caller"]},"Action":["sts:AssumeRole"]}]}`

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Error  string
}

func createUser(lab *harness.Lab, uid string, args ...string) harness.S3Client {
	lab.T.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, "first", append([]string{"user", "create", "--uid", uid, "--display-name", uid}, args...)...)
	if err != nil {
		lab.T.Fatal(err)
	}
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		lab.T.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	return harness.S3Client{AccessKey: user.Keys[0].AccessKey, SecretKey: user.Keys[0].SecretKey}
}

// as returns a client of the zone with the keys of user.
func as(zone, user harness.S3Client) harness.S3Client {
	zone.AccessKey, zone.SecretKey = user.AccessKey, user.SecretKey
	return zone
}

func createRole(lab *harness.Lab, client harness.S3Client, name string) {
	lab.T.Helper()
	requireOK(lab.T, call(lab, client, "iam", url.Values{"Action": {"CreateRole"}, "RoleName": {name}, "Path": {"/"}, "AssumeRolePolicyDocument": {trust}}))
}

func deleteRole(lab *harness.Lab, client harness.S3Client, name string) {
	lab.T.Helper()
	requireOK(lab.T, call(lab, client, "iam", url.Values{"Action": {"DeleteRole"}, "RoleName": {name}}))
}

func getRole(lab *harness.Lab, client harness.S3Client, name string) answer {
	lab.T.Helper()
	return call(lab, client, "iam", url.Values{"Action": {"GetRole"}, "RoleName": {name}})
}

func assumeRole(lab *harness.Lab, client harness.S3Client, name string) answer {
	lab.T.Helper()
	return call(lab, client, "sts", url.Values{"Action": {"AssumeRole"}, "RoleArn": {"arn:aws:iam:::role/" + name}, "RoleSessionName": {"tc-session"}})
}

// call sends a request of the IAM or STS API. Of the answer, which can have
// credentials, it keeps the status and the error code.
func call(lab *harness.Lab, client harness.S3Client, service string, form url.Values) answer {
	lab.T.Helper()
	headers := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	r := harness.S3Do(lab.T, lab.Ctx, client, service, http.MethodPost, "/", []byte(form.Encode()), headers)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		a.Error = harness.S3ErrorCode(r.Body)
	}
	lab.T.Logf("%s %s at %s: %+v", form.Get("Action"), form.Get("RoleName")+form.Get("RoleArn"), client.Endpoint, a)
	return a
}

// waitForRole waits up to three minutes until the zone returns the role.
func waitForRole(lab *harness.Lab, client harness.S3Client, name string) {
	lab.T.Helper()
	requireOK(lab.T, poll(func() answer { return getRole(lab, client, name) }, http.StatusOK, 3*time.Minute))
}

// waitUntilAssumed waits up to three minutes until the user can assume the role.
func waitUntilAssumed(lab *harness.Lab, client harness.S3Client, name string) {
	lab.T.Helper()
	requireOK(lab.T, poll(func() answer { return assumeRole(lab, client, name) }, http.StatusOK, 3*time.Minute))
}

// waitSynced waits until the second zone has caught up with the first one.
func waitSynced(lab *harness.Lab) {
	lab.T.Helper()
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		lab.T.Fatalf("condition not established: the second zone has not caught up: %v", err)
	}
}

// poll repeats a request until it has the status want, at most for bound, and
// returns the last answer.
func poll(request func() answer, want int, bound time.Duration) answer {
	a := request()
	for deadline := time.Now().Add(bound); a.Status != want && time.Now().Before(deadline); a = request() {
		time.Sleep(time.Second)
	}
	return a
}

func requireOK(t *testing.T, a answer) {
	t.Helper()
	if a.Status != http.StatusOK {
		t.Fatalf("condition not established: the request has the answer %+v", a)
	}
}

func requireNoRole(t *testing.T, get answer) {
	t.Helper()
	if get.Status != http.StatusNotFound {
		t.Fatalf("control not established: GetRole in the first zone after the deletion: %+v", get)
	}
}
