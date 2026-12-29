package copy_source_preconditions_ignored_test

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-copy-preconditions"
	source = bucket + "/source"

	copySource  = "X-Amz-Copy-Source"
	ifMatch     = "X-Amz-Copy-Source-If-Match"
	ifNoneMatch = "X-Amz-Copy-Source-If-None-Match"

	sourceData, oldData = "bytes of the source", "bytes of the destination"
)

// TestCopySourcePreconditions reports whether CopyObject copies although a
// condition on the ETag of the source does not hold.
func TestCopySourcePreconditions(t *testing.T) {
	// Given a source object and a gateway that copies it if its ETag matches.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	etag := store(t, lab, source, sourceData)
	if got := copyOver(t, lab, "/control", ifMatch, etag); !got.replaced() {
		t.Fatalf("control not established: a copy with a matching ETag: %+v", got)
	}

	// When it is copied over another object if its ETag is one that it does not
	// have, and if its ETag is not the one that it has.
	wrong := copyOver(t, lab, "/if-match", ifMatch, `"00000000000000000000000000000000"`)
	current := copyOver(t, lab, "/if-none-match", ifNoneMatch, etag)

	// Then an affected version replaces both destinations, and a fixed one
	// refuses both copies and leaves them.
	lab.Report(judge(wrong, current))
}

// store writes data to path and returns its ETag.
func store(t *testing.T, lab *harness.Lab, path, data string) string {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte(data), nil)
	harness.S3Require(t, r, http.StatusOK)
	etag := r.Headers.Get("ETag")
	if etag == "" {
		t.Fatalf("%s has no ETag", path)
	}
	return etag
}

// copyOver writes an object to key, copies the source over it under the
// condition of header, and reads it.
func copyOver(t *testing.T, lab *harness.Lab, key, header, etag string) attempt {
	t.Helper()
	store(t, lab, bucket+key, oldData)
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+key, nil,
		http.Header{copySource: {source}, header: {etag}})
	got := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+key, nil, nil)
	harness.S3Require(t, got, http.StatusOK)
	a := attempt{Condition: header, Status: r.Code, Code: harness.S3ErrorCode(r.Body), Data: string(got.Body)}
	t.Logf("copy to %s with %s: %s: %+v", key, header, etag, a)
	return a
}
