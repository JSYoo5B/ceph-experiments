package iam_null_condition_ignores_value_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	nullTrue, nullFalse = "tc-null-true", "tc-null-false"
	// policy allows the user "tc-writer" to upload to the bucket %[1]s and denies it
	// again on the condition that the header x-amz-grant-read is absent (Null is
	// "true") or present ("false").
	policy = `{"Version":"2012-10-17","Statement":[
{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam:::user/tc-writer"},"Action":"s3:PutObject","Resource":"arn:aws:s3:::%[1]s/*"},
{"Effect":"Deny","Principal":{"AWS":"arn:aws:iam:::user/tc-writer"},"Action":"s3:PutObject","Resource":"arn:aws:s3:::%[1]s/*","Condition":{"Null":{"s3:x-amz-grant-read":"%[2]s"}}}]}`
)

// TestNullCondition reports whether a bucket policy ignores the value of a Null
// condition.
func TestNullCondition(t *testing.T) {
	// Given a bucket that denies uploads without the header, and one that denies
	// those with it.
	lab := harness.Start(t)
	lab.OwnBuckets(nullTrue, nullFalse)
	writer := createUser(t, lab, "tc-writer")
	for bucket, value := range map[string]string{nullTrue: "true", nullFalse: "false"} {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?policy", fmt.Appendf(nil, policy, bucket, value), nil), http.StatusOK, http.StatusNoContent)
	}

	// When the user uploads an object with the header and one without it to both.
	header := http.Header{"X-Amz-Grant-Read": {"id=tc-writer"}}
	upload := func(bucket string) answers {
		return answers{
			With:    do(t, lab, writer, http.MethodPut, "/"+bucket+"/with", []byte("data"), header),
			Without: do(t, lab, writer, http.MethodPut, "/"+bucket+"/without", []byte("data"), nil),
		}
	}
	o := observation{True: upload(nullTrue), False: upload(nullFalse)}

	// Then an affected version treats both policies alike and allows the upload that
	// the second one denies. A fixed one denies the other upload there.
	lab.Report(judge(o))
}

// do sends a request and returns its answer.
func do(t *testing.T, lab *harness.Lab, client harness.S3Client, method, path string, body []byte, headers http.Header) answer {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, client, "s3", method, path, body, headers)
	a := answer{Status: r.Code}
	if r.Code != http.StatusOK {
		a.Error = harness.S3ErrorCode(r.Body)
	}
	t.Logf("%s %s: %+v", method, path, a)
	return a
}

// createUser creates the user and returns a client with its key.
func createUser(t *testing.T, lab *harness.Lab, uid string) harness.S3Client {
	t.Helper()
	var user struct {
		Keys []struct {
			AccessKey string `json:"access_key"`
			SecretKey string `json:"secret_key"`
		} `json:"keys"`
	}
	out := harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "user", "create", "--uid", uid, "--display-name", uid)
	if json.Unmarshal(out, &user) != nil || len(user.Keys) != 1 {
		t.Fatalf("condition not established: got %d bytes without a user that has one key", len(out))
	}
	client := lab.S3
	client.AccessKey, client.SecretKey = user.Keys[0].AccessKey, user.Keys[0].SecretKey
	return client
}
