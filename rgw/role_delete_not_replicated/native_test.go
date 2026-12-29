package role_delete_not_replicated_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	role   = "tc-role"
	marker = "tc-marker"
	trust  = `{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":{"AWS":["arn:aws:iam:::user/tc-caller"]},"Action":["sts:AssumeRole"]}]}`
)

// TestRoleDelete reports whether a role that was deleted in one zone can still be
// assumed in the other.
func TestRoleDelete(t *testing.T) {
	// Given a role that both zones return and that a user can assume in the second.
	lab := harness.Start(t)
	first, second := lab.S3Client(lab.Zone("first").Gateway), lab.S3Client(lab.Zone("second").Gateway)
	manager := createUser(t, lab, "tc-manager", "--caps", "roles=*")
	caller := createUser(t, lab, "tc-caller")
	createRole(t, lab, as(first, manager), role)
	before := result{
		Get:    wait(t, func() answer { return getRole(t, lab, as(second, manager), role) }, http.StatusOK, 3*time.Minute),
		Assume: wait(t, func() answer { return assumeRole(t, lab, as(second, caller)) }, http.StatusOK, 3*time.Minute),
	}
	t.Logf("the second zone before the deletion: %+v", before)

	// When the role is deleted in the first zone, and a role that was created after
	// this has reached the second zone.
	require(t, call(t, lab, as(first, manager), "iam", url.Values{"Action": {"DeleteRole"}, "RoleName": {role}}))
	createRole(t, lab, as(first, manager), marker)
	wait(t, func() answer { return getRole(t, lab, as(second, manager), marker) }, http.StatusOK, 3*time.Minute)
	if _, err := lab.Realm.WaitSyncReady(lab.Ctx, "second", "first"); err != nil {
		t.Fatalf("condition not established: the second zone did not catch up: %v", err)
	}

	// Then the second zone of an affected version still has the role after another
	// minute and gives out credentials for it, and a fixed one does not know it.
	master := getRole(t, lab, as(first, manager), role)
	after := result{
		Get:    poll(func() answer { return getRole(t, lab, as(second, manager), role) }, http.StatusNotFound, time.Minute),
		Assume: assumeRole(t, lab, as(second, caller)),
	}
	t.Logf("after the deletion the first zone has %+v and the second %+v", master, after)
	lab.Report(judge(before, master, after))
}

func createUser(t *testing.T, lab *harness.Lab, uid string, args ...string) harness.S3Client {
	t.Helper()
	out, err := lab.Realm.ZoneAdmin(lab.Ctx, "first", append([]string{"user", "create", "--uid", uid, "--display-name", uid}, args...)...)
	if err != nil {
		t.Fatal(err)
	}
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		t.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	return harness.S3Client{AccessKey: user.Keys[0].AccessKey, SecretKey: user.Keys[0].SecretKey}
}

// as returns a client of the zone with the keys of user.
func as(zone, user harness.S3Client) harness.S3Client {
	zone.AccessKey, zone.SecretKey = user.AccessKey, user.SecretKey
	return zone
}

func createRole(t *testing.T, lab *harness.Lab, client harness.S3Client, name string) {
	t.Helper()
	require(t, call(t, lab, client, "iam", url.Values{"Action": {"CreateRole"}, "RoleName": {name}, "Path": {"/"}, "AssumeRolePolicyDocument": {trust}}))
}

func getRole(t *testing.T, lab *harness.Lab, client harness.S3Client, name string) answer {
	t.Helper()
	return call(t, lab, client, "iam", url.Values{"Action": {"GetRole"}, "RoleName": {name}})
}

func assumeRole(t *testing.T, lab *harness.Lab, client harness.S3Client) answer {
	t.Helper()
	return call(t, lab, client, "sts", url.Values{"Action": {"AssumeRole"}, "RoleArn": {"arn:aws:iam:::role/" + role}, "RoleSessionName": {"tc-session"}})
}

// call sends a request of the IAM or STS API. Of the answer, which can have
// credentials, it keeps the status and the error code.
func call(t *testing.T, lab *harness.Lab, client harness.S3Client, service string, form url.Values) answer {
	t.Helper()
	headers := http.Header{"Content-Type": {"application/x-www-form-urlencoded"}}
	r := harness.S3Do(t, lab.Ctx, client, service, http.MethodPost, "/", []byte(form.Encode()), headers)
	if r.Code == http.StatusOK {
		return answer{Status: r.Code}
	}
	return answer{r.Code, harness.S3ErrorCode(r.Body)}
}

func require(t *testing.T, a answer) {
	t.Helper()
	if a.Status != http.StatusOK {
		t.Fatalf("condition not established: a request to the first zone has the answer %+v", a)
	}
}

// wait repeats a request until it has the status want and fails after bound.
func wait(t *testing.T, request func() answer, want int, bound time.Duration) answer {
	t.Helper()
	a := poll(request, want, bound)
	if a.Status != want {
		t.Fatalf("condition not established: a request to the second zone has the answer %+v", a)
	}
	return a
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
