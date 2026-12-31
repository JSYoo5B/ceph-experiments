package policy_wildcard_no_backtracking

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// result is the answer to an upload and whether the object exists after it.
type result struct {
	Status int
	Code   string
	Exists bool
}

var (
	stored  = result{Status: http.StatusOK, Exists: true}
	refused = result{Status: http.StatusForbidden, Code: "AccessDenied"}
)

func putPolicy(lab *harness.Lab, bucket, policy string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)
}

// upload stores an object as the owner of the bucket and looks for it.
func upload(lab *harness.Lab, bucket, key string) result {
	lab.T.Helper()
	path := "/" + bucket + "/" + key
	put := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte("bytes"), nil)
	get := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil)
	harness.S3Require(lab.T, get, http.StatusOK, http.StatusNotFound)
	r := result{Status: put.Code, Code: harness.S3ErrorCode(put.Body), Exists: get.Code == http.StatusOK}
	lab.T.Logf("PUT %s: %+v", path, r)
	return r
}

func requireRefused(t *testing.T, r result) {
	t.Helper()
	if r != refused {
		t.Fatalf("control not established: a key that the policy denies: %+v", r)
	}
}

func requireStored(t *testing.T, r result) {
	t.Helper()
	if r != stored {
		t.Fatalf("control not established: a key that the policy does not name: %+v", r)
	}
}
