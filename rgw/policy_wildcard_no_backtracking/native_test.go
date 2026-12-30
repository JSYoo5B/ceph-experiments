package policy_wildcard_no_backtracking_test

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-wildcard"
	policy = `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":"*","Action":"s3:PutObject","Resource":"arn:aws:s3:::` + bucket + `/*.js"}]}`
)

// TestPolicyWildcard reports whether a Deny for a suffix misses a key that has
// the first character of the suffix earlier too.
func TestPolicyWildcard(t *testing.T) {
	// Given a bucket whose policy denies uploads of *.js. It refuses test.js and
	// takes test.txt.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)
	if u := put(t, lab, "test.js"); !u.refused() {
		t.Fatalf("control not established: a key that the policy denies: %+v", u)
	}
	if u := put(t, lab, "test.txt"); !u.stored() {
		t.Fatalf("control not established: a key that the policy does not name: %+v", u)
	}

	// When the key has another dot before the suffix.
	u := put(t, lab, "test.1.js")

	// Then an affected version finds no match and stores the object, and a fixed
	// one refuses it.
	lab.Report(judge(u))
}

// put uploads an object as the owner of the bucket and looks for it.
func put(t *testing.T, lab *harness.Lab, key string) upload {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte("bytes"), nil)
	got := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"/"+key, nil, nil)
	harness.S3Require(t, got, http.StatusOK, http.StatusNotFound)
	u := upload{Status: r.Code, Code: harness.S3ErrorCode(r.Body), Exists: got.Code == http.StatusOK}
	t.Logf("PUT %s: %+v", key, u)
	return u
}
