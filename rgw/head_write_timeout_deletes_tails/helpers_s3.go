package head_write_timeout_deletes_tails

import (
	"bytes"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// payload is large enough to be stored in tail objects.
var payload = bytes.Repeat([]byte("ceph"), 3<<20)

// upload stores an object in the storage class COLD and returns the status of the answer.
func upload(lab *harness.Lab, name string) int {
	lab.T.Helper()
	start := time.Now()
	response := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+name, payload, http.Header{"X-Amz-Storage-Class": {"COLD"}})
	lab.T.Logf("upload of %s: status %d after %s", name, response.Code, time.Since(start).Round(time.Second))
	return response.Code
}

func requireStatus(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("condition not established: the upload has the status %d, want %d", got, want)
	}
}

// object has the statuses of a HEAD and a GET request, and the error code of the latter.
// Right tells whether the answer is the data.
type object struct {
	Head, Get int
	Code      string
	Right     bool
}

var (
	intact = object{Head: http.StatusOK, Get: http.StatusOK, Right: true}
	// dataMissing is an object whose head has no data and whose tail objects do not exist.
	// The gateway finds this out before it has sent any data.
	dataMissing = object{Head: http.StatusOK, Get: http.StatusNotFound, Code: "NoSuchKey"}
)

// read reads an object. An answer that stops before its end fails the test.
func read(lab *harness.Lab, name string) object {
	lab.T.Helper()
	path := "/" + bucket + "/" + name
	head := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, path, nil, nil)
	get := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil)
	o := object{Head: head.Code, Get: get.Code, Code: harness.S3ErrorCode(get.Body), Right: bytes.Equal(get.Body, payload)}
	lab.T.Logf("read %s: %+v, %d bytes", name, o, len(get.Body))
	return o
}

func requireIntact(t *testing.T, o object) {
	t.Helper()
	if o != intact {
		t.Fatalf("control not established: the object: %+v", o)
	}
}
