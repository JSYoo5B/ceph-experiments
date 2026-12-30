package multipart_complete_ignores_if_none_match_test

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket           = "/tc-create-only"
	oldData, newData = "old data", "new data"
)

// TestCompleteIfNoneMatch reports whether the completion of a multipart upload
// ignores the header If-None-Match and replaces an object.
func TestCompleteIfNoneMatch(t *testing.T) {
	// Given an object, which an upload in a single request does not replace if it has
	// the header, and a multipart upload with the header that stores a new key.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"/object", []byte(oldData), nil), http.StatusOK)
	o := observation{
		Put:    read(t, lab, "/object", harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"/object", []byte(newData), createOnly())),
		NewKey: complete(t, lab, "/new"),
	}

	// When a multipart upload to the existing key is completed with the header.
	o.Existing = complete(t, lab, "/object")

	// Then an affected version replaces the object, and a fixed one refuses the
	// completion.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func createOnly() http.Header { return http.Header{"If-None-Match": {"*"}} }

// complete uploads the new data as one part and completes the upload with the
// header.
func complete(t *testing.T, lab *harness.Lab, key string) result {
	t.Helper()
	upload := harness.S3StartUpload(t, lab.Ctx, lab.S3, bucket+key, nil)
	upload.Part(t, []byte(newData), nil)
	return read(t, lab, key, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPost, upload.URL, upload.Completion(), createOnly()))
}

// read returns the answer to an upload and the data that the key has after it.
func read(t *testing.T, lab *harness.Lab, key string, uploaded harness.S3Response) result {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+key, nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	// An error can also follow the status 200.
	return result{Status: uploaded.Code, Error: harness.S3ErrorCode(uploaded.Body), Data: string(r.Body)}
}
