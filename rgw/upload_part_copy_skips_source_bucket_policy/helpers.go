package upload_part_copy_skips_source_bucket_policy

import (
	"bytes"
	"encoding/xml"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/rgw"
)

// createUser creates a user and returns a client with its credentials.
func createUser(lab *harness.Lab, id string) harness.S3Client {
	lab.T.Helper()
	created, err := lab.Gateway.CreateUser(lab.Ctx, rgw.UserConfig{ID: id, DisplayName: id})
	if err != nil {
		lab.T.Fatal(err)
	}
	client := lab.S3
	client.AccessKey, client.SecretKey, err = created.CreationKey().Credentials()
	if err != nil {
		lab.T.Fatal(err)
	}
	return client
}

// put creates a bucket or an object, or sets a policy. The buckets go with the cluster.
func put(lab *harness.Lab, user harness.S3Client, path string, body []byte, headers http.Header) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, user, "s3", http.MethodPut, path, body, headers), http.StatusOK, http.StatusNoContent)
}

// result is the answer to a part copy. Same reports whether the object made from
// the part has the bytes of the source.
type result struct {
	Status int
	Code   string
	Same   bool
}

var (
	copied = result{Status: http.StatusOK, Same: true}
	denied = result{Status: http.StatusForbidden, Code: "AccessDenied"}
)

// copyPart copies the source as the only part of an upload to target. If this succeeds, it
// completes the upload and compares the new object with data.
func copyPart(lab *harness.Lab, user harness.S3Client, source, target string, data []byte) result {
	lab.T.Helper()
	upload := harness.S3StartUpload(lab.T, lab.Ctx, user, target, nil)
	response := harness.S3Do(lab.T, lab.Ctx, user, "s3", http.MethodPut, upload.URL+"&partNumber=1", nil, http.Header{"X-Amz-Copy-Source": {source}})
	r := result{Status: response.Code}
	if r.Status != http.StatusOK {
		r.Code = harness.S3ErrorCode(response.Body)
		lab.T.Logf("UploadPartCopy to %s: %+v", target, r)
		return r
	}
	var part struct {
		ETag string `xml:"ETag"`
	}
	if err := xml.Unmarshal(response.Body, &part); err != nil || part.ETag == "" {
		lab.T.Fatalf("the copied part has no ETag (%v): %s", err, response.Body)
	}
	document := "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + part.ETag + "</ETag></Part></CompleteMultipartUpload>"
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, user, "s3", http.MethodPost, upload.URL, []byte(document), nil), http.StatusOK)
	object := harness.S3Do(lab.T, lab.Ctx, user, "s3", http.MethodGet, target, nil, nil)
	harness.S3Require(lab.T, object, http.StatusOK)
	r.Same = bytes.Equal(object.Body, data)
	lab.T.Logf("UploadPartCopy to %s: %+v", target, r)
	return r
}

func requireCopied(t *testing.T, got result) {
	t.Helper()
	if got != copied {
		t.Fatalf("control not established: a part copy without a policy: %+v", got)
	}
}

func requireForbidden(lab *harness.Lab, user harness.S3Client, method, path string, headers http.Header) {
	lab.T.Helper()
	if r := harness.S3Do(lab.T, lab.Ctx, user, "s3", method, path, nil, headers); r.Code != http.StatusForbidden {
		lab.T.Fatalf("control not established: %s %s, which the policy denies, has the status %d", method, path, r.Code)
	}
}
