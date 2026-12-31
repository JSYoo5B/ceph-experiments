package iam_null_condition_ignores_value

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Error  string
}

var (
	allowed = answer{Status: http.StatusOK}
	denied  = answer{http.StatusForbidden, "AccessDenied"}
)

// answers has the answers to an upload with the key of the condition and to one without it.
type answers struct {
	With, Without answer
}

// upload stores an object. The header x-amz-grant-read has the value grantRead, unless this
// is empty.
func upload(lab *harness.Lab, client harness.S3Client, path, grantRead string) answer {
	lab.T.Helper()
	var headers http.Header
	if grantRead != "" {
		headers = http.Header{"X-Amz-Grant-Read": {grantRead}}
	}
	r := harness.S3Do(lab.T, lab.Ctx, client, "s3", http.MethodPut, path, []byte("data"), headers)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		a.Error = harness.S3ErrorCode(r.Body)
	}
	lab.T.Logf("PUT %s: %+v", path, a)
	return a
}

func requireAnswers(t *testing.T, got, want answers) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the answers are %+v, want %+v", got, want)
	}
}

func putPolicy(lab *harness.Lab, bucket, policy string) {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(policy), nil)
	harness.S3Require(lab.T, r, http.StatusOK, http.StatusNoContent)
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
