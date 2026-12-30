package iam_arn_condition_never_matches_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-encrypted"
	keyOne = "arn:aws:kms:us-east-1:111122223333:key/one"
	keyTwo = "arn:aws:kms:us-east-1:111122223333:key/two"
)

// TestArnCondition reports whether a policy that denies uploads with an ARN
// operator in its condition has no effect.
func TestArnCondition(t *testing.T) {
	// Given a bucket that takes objects with either of two KMS keys. A policy with
	// StringNotEquals denies all keys but the first one.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket[1:])
	require(t, store(t, lab, "without-policy", keyTwo), http.StatusOK)
	setPolicy(t, lab, "StringNotEquals")
	require(t, store(t, lab, "string-one", keyOne), http.StatusOK)
	if r := store(t, lab, "string-two", keyTwo); r != denied {
		t.Fatalf("control not established: an upload that StringNotEquals denies: %+v", r)
	}

	// When the same policy has ArnNotEquals instead.
	setPolicy(t, lab, "ArnNotEquals")
	require(t, store(t, lab, "arn-one", keyOne), http.StatusOK)
	r := store(t, lab, "arn-two", keyTwo)
	stored := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, bucket+"/arn-two", nil, nil)
	head := object{Status: stored.Code, Key: stored.Headers.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id")}
	t.Logf("HEAD of the object with the second key: %+v", head)

	// Then an affected gateway stores the object with the second key, because the
	// condition never matches, and a fixed one denies it.
	lab.Report(judge(r, head))
}

// setPolicy denies uploads unless their KMS key is the first one.
func setPolicy(t *testing.T, lab *harness.Lab, operator string) {
	t.Helper()
	policy := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":"*","Action":"s3:PutObject",
"Resource":"arn:aws:s3:::%s/*","Condition":{"%s":{"s3:x-amz-server-side-encryption-aws-kms-key-id":"%s"}}}]}`, bucket[1:], operator, keyOne)
	require(t, send(t, lab, lab.S3, http.MethodPut, bucket+"?policy", policy, nil), http.StatusOK, http.StatusNoContent)
}

// store uploads an object that is encrypted with key.
func store(t *testing.T, lab *harness.Lab, object, key string) reply {
	t.Helper()
	return send(t, lab, lab.S3, http.MethodPut, bucket+"/"+object, "data", http.Header{
		"X-Amz-Server-Side-Encryption": {"aws:kms"}, "X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id": {key},
	})
}

func send(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path, body string, headers http.Header) reply {
	t.Helper()
	response := harness.S3Do(t, lab.Ctx, client, "s3", method, path, []byte(body), headers)
	r := reply{Status: response.Code}
	if r.Status >= http.StatusBadRequest {
		r.Code = harness.S3ErrorCode(response.Body)
	}
	t.Logf("%s %s: %+v", method, path, r)
	return r
}

func require(t *testing.T, r reply, want ...int) {
	t.Helper()
	if !slices.Contains(want, r.Status) {
		t.Fatalf("got %+v, want %v", r, want)
	}
}
