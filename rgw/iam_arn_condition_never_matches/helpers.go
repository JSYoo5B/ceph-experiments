package iam_arn_condition_never_matches

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// reply is the status of an answer and the S3 code of an error.
type reply struct {
	Status int
	Code   string
}

var (
	stored = reply{Status: http.StatusOK}
	denied = reply{Status: http.StatusForbidden, Code: "AccessDenied"}
)

// object is the answer to a HEAD request: its status and the KMS key that the object has.
type object struct {
	Status int
	Key    string
}

var noObject = object{Status: http.StatusNotFound}

func objectWith(key string) object { return object{Status: http.StatusOK, Key: key} }

// denyUploads gives the bucket a policy that denies uploads whose condition key compares with
// the value.
func denyUploads(lab *harness.Lab, bucket, operator, conditionKey, value string) {
	lab.T.Helper()
	policy := fmt.Sprintf(`{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":"*","Action":"s3:PutObject",
"Resource":"arn:aws:s3:::%s/*","Condition":{"%s":{"%s":"%s"}}}]}`, bucket, operator, conditionKey, value)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)
}

// upload uploads an object that is encrypted with the KMS key.
func upload(lab *harness.Lab, bucket, name, key string) reply {
	lab.T.Helper()
	response := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+name, []byte("data"), http.Header{
		"X-Amz-Server-Side-Encryption": {"aws:kms"}, "X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id": {key},
	})
	r := reply{Status: response.Code}
	if r.Status >= http.StatusBadRequest {
		r.Code = harness.S3ErrorCode(response.Body)
	}
	lab.T.Logf("upload of %s/%s with %s: %+v", bucket, name, key, r)
	return r
}

func head(lab *harness.Lab, bucket, name string) object {
	lab.T.Helper()
	response := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, "/"+bucket+"/"+name, nil, nil)
	o := object{Status: response.Code, Key: response.Headers.Get("X-Amz-Server-Side-Encryption-Aws-Kms-Key-Id")}
	lab.T.Logf("HEAD of %s/%s: %+v", bucket, name, o)
	return o
}

func requireStored(t *testing.T, r reply) {
	t.Helper()
	if r != stored {
		t.Fatalf("control not established: an upload that nothing denies: %+v", r)
	}
}

func requireDenied(t *testing.T, r reply, o object) {
	t.Helper()
	if r != denied || o != noObject {
		t.Fatalf("control not established: an upload that the policy denies: %+v, HEAD %+v", r, o)
	}
}
