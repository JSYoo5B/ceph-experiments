package policy_string_not_equals_multiple_values

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Code   string
}

var (
	allowed = answer{Status: http.StatusOK}
	denied  = answer{http.StatusForbidden, "AccessDenied"}
)

func putPolicy(lab *harness.Lab, bucket, policy string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)
}

func list(lab *harness.Lab, user harness.S3Client, bucket, prefix string) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, user, "s3", http.MethodGet, "/"+bucket+"?prefix="+prefix, nil, nil)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		a.Code = harness.S3ErrorCode(r.Body)
	}
	lab.T.Logf("list %s with the prefix %s: %+v", bucket, prefix, a)
	return a
}

func requireDenied(t *testing.T, a answer) {
	t.Helper()
	if a != denied {
		t.Fatalf("control not established: the excluded prefix: %+v", a)
	}
}

func requireAllowed(t *testing.T, a answer) {
	t.Helper()
	if a != allowed {
		t.Fatalf("control not established: another prefix: %+v", a)
	}
}

// createUser creates the user and returns a client with its key.
func createUser(lab *harness.Lab, uid string) harness.S3Client {
	lab.T.Helper()
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	out := harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "user", "create", "--uid", uid, "--display-name", uid)
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		lab.T.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}
