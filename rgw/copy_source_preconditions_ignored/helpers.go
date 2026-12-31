package copy_source_preconditions_ignored

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-copy-preconditions"

	sourceData, oldData = "bytes of the source", "bytes of the destination"
)

// attempt is the answer to a copy and what the destination has after it.
type attempt struct {
	Status int
	Code   string
	Data   string
}

var (
	replaced           = attempt{Status: http.StatusOK, Data: sourceData}
	preconditionFailed = attempt{Status: http.StatusPreconditionFailed, Code: "PreconditionFailed", Data: oldData}
)

// notModified tells whether the copy was refused with 304. The code in the body does not
// matter, because this status should have no body.
func (a attempt) notModified() bool {
	return a.Status == http.StatusNotModified && a.Data == oldData
}

// store writes data to the object and returns its ETag.
func store(lab *harness.Lab, object, data string) string {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+object, []byte(data), nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	etag := r.Headers.Get("ETag")
	if etag == "" {
		lab.T.Fatalf("%s has no ETag", object)
	}
	return etag
}

// copyOver writes an object, copies the source over it with the condition in the header, and
// reads it.
func copyOver(lab *harness.Lab, object, header, etag string) attempt {
	lab.T.Helper()
	store(lab, object, oldData)
	path := "/" + bucket + "/" + object
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, nil,
		http.Header{"X-Amz-Copy-Source": {"/" + bucket + "/source"}, header: {etag}})
	got := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil)
	harness.S3Require(lab.T, got, http.StatusOK)
	a := attempt{Status: r.Code, Code: harness.S3ErrorCode(r.Body), Data: string(got.Body)}
	lab.T.Logf("copy to %s with %s: %s: %+v", object, header, etag, a)
	return a
}

func requireReplaced(t *testing.T, a attempt) {
	t.Helper()
	if a != replaced {
		t.Fatalf("control not established: a copy with a matching ETag: %+v", a)
	}
}
