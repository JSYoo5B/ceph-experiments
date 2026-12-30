package upload_part_copy_skips_source_bucket_policy_test

import (
	"bytes"
	"encoding/xml"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

const (
	source, target = "/tc-source", "/tc-target"
	reader         = "tc-reader"
	policy         = `{"Version":"2012-10-17","Statement":[{"Effect":"Deny","Principal":{"AWS":["arn:aws:iam:::user/tc-reader"]},"Action":"s3:GetObject","Resource":"arn:aws:s3:::tc-source/*"}]}`
)

// TestPartCopySourcePolicy reports whether a user can copy an object with
// UploadPartCopy although the policy of its bucket denies the user to read it.
func TestPartCopySourcePolicy(t *testing.T) {
	// Given an object that its ACL lets another user read, who can copy it as a
	// part.
	lab := harness.Start(t)
	// The buckets go with the cluster.
	owner, other := createUser(t, lab, "tc-owner"), createUser(t, lab, reader)
	data := bytes.Repeat([]byte("0123456789abcdef"), 6<<20/16)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, owner, "s3", http.MethodPut, source, nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, other, "s3", http.MethodPut, target, nil, nil), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, owner, "s3", http.MethodPut, source+"/object", data, http.Header{"X-Amz-Grant-Read": {"id=" + reader}}), http.StatusOK)
	if r := copyPart(t, lab, other, "/allowed", data); r != copied {
		t.Fatalf("control not established: a part copy without a policy: %+v", r)
	}

	// When the policy of the source bucket denies the user to read its objects,
	// which a GET and CopyObject obey, and the user copies the object as a part.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, owner, "s3", http.MethodPut, source+"?policy", []byte(policy), nil), http.StatusOK, http.StatusNoContent)
	if r := harness.S3Do(t, lab.Ctx, other, "s3", http.MethodGet, source+"/object", nil, nil); r.Code != http.StatusForbidden {
		t.Fatalf("control not established: a GET that the policy denies has status %d", r.Code)
	}
	if r := harness.S3Do(t, lab.Ctx, other, "s3", http.MethodPut, target+"/object-copy", nil, http.Header{"X-Amz-Copy-Source": {source + "/object"}}); r.Code != http.StatusForbidden {
		t.Fatalf("control not established: a CopyObject that the policy denies has status %d", r.Code)
	}

	// Then an affected gateway copies the data, and a fixed one denies it.
	lab.Report(judge(copyPart(t, lab, other, "/denied", data)))
}

// copyPart copies the object as the only part of an upload to key in the target
// bucket. If this succeeds, it completes the upload and compares the new object
// with data.
func copyPart(t *testing.T, lab *harness.Lab, client harness.S3Client, key string, data []byte) result {
	t.Helper()
	upload := harness.S3StartUpload(t, lab.Ctx, client, target+key, nil)
	response := harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPut, upload.URL+"&partNumber=1", nil, http.Header{"X-Amz-Copy-Source": {source + "/object"}})
	r := result{Status: response.Code}
	if r.Status != http.StatusOK {
		r.Code = harness.S3ErrorCode(response.Body)
		t.Logf("UploadPartCopy to %s: %+v", key, r)
		return r
	}
	var part struct {
		ETag string `xml:"ETag"`
	}
	if err := xml.Unmarshal(response.Body, &part); err != nil || part.ETag == "" {
		t.Fatalf("the copied part has no ETag (%v): %s", err, response.Body)
	}
	document := "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + part.ETag + "</ETag></Part></CompleteMultipartUpload>"
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, client, "s3", http.MethodPost, upload.URL, []byte(document), nil), http.StatusOK)
	object := harness.S3Do(t, lab.Ctx, client, "s3", http.MethodGet, target+key, nil, nil)
	harness.S3Require(t, object, http.StatusOK)
	r.Same = bytes.Equal(object.Body, data)
	t.Logf("UploadPartCopy to %s: %+v", key, r)
	return r
}

// createUser creates a user and returns a client with its credentials.
func createUser(t *testing.T, lab *harness.Lab, id string) harness.S3Client {
	t.Helper()
	created, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: id, DisplayName: id})
	if err != nil {
		t.Fatal(err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey, err = created.CreationKey().Credentials()
	if err != nil {
		t.Fatal(err)
	}
	return client
}
