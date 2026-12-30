package long_key_location_leaks_memory_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-location"

// TestLongKeyLocation reports whether the answer to the completion of a multipart
// upload with a long key contains memory of the gateway.
func TestLongKeyLocation(t *testing.T) {
	// Given a gateway that returns the address of an upload with a short key.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	short := complete(t, lab, "/"+bucket+"/short")

	// When an upload is completed whose address is longer than 1 KiB.
	long := complete(t, lab, "/"+bucket+"/"+strings.Repeat("k", 1020))

	// Then an affected version cuts the address off and fills it up with other
	// bytes. A fixed one returns it in full.
	t.Logf("short: %+v, long: %+v", short, long)
	lab.Report(judge(short, long))
}

// complete uploads one part to path, completes the upload and compares the address
// in the answer.
func complete(t *testing.T, lab *harness.Lab, path string) location {
	t.Helper()
	upload := harness.S3StartUpload(t, lab.Ctx, lab.S3, path, nil)
	upload.Part(t, []byte("data"), nil)
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPost, upload.URL, upload.Completion(), nil)
	harness.S3Require(t, r, http.StatusOK)
	return compare(string(r.Body), lab.S3.Endpoint+path)
}
