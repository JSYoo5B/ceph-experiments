package append_other_storage_class_unreadable_test

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-append"
	size   = 1 << 20
)

// TestAppendOtherClass reports whether an append with another storage class makes
// an object without one unreadable.
func TestAppendOtherClass(t *testing.T) {
	// Given an object that was made with two appends without a storage class and
	// can be read.
	lab := harness.Start(t)
	lab.OwnBuckets(strings.TrimPrefix(bucket, "/"))
	appendParts(t, lab, bucket+"/standard", "")
	control := send(t, lab, http.MethodGet, bucket+"/standard", "", nil)

	// When the second append to another object names a class with another pool.
	appendParts(t, lab, bucket+"/mixed", "COLD")
	for _, pool := range []string{"default.rgw.buckets.data", "tc-append.cold.data"} {
		t.Logf("objects in %s:\n%s", pool, lab.Exec("rados", "--pool", pool, "ls"))
	}

	// Then an affected gateway looks for the second part in the pool of STANDARD
	// and cannot return the object, and a fixed one returns both parts.
	lab.Report(judge(control, send(t, lab, http.MethodGet, bucket+"/mixed", "", nil)))
}

// parts returns the data of the two appends.
func parts() (first, second string) { return strings.Repeat("a", size), strings.Repeat("b", size) }

// appendParts makes an object with two appends, the second one with class if it
// is not empty. Both must succeed.
func appendParts(t *testing.T, lab *harness.Lab, path, class string) {
	t.Helper()
	first, second := parts()
	headers := http.Header{}
	if class != "" {
		headers.Set("X-Amz-Storage-Class", class)
	}
	for _, r := range []reply{
		send(t, lab, http.MethodPut, path+"?append=&position=0", first, nil),
		send(t, lab, http.MethodPut, fmt.Sprintf("%s?append=&position=%d", path, size), second, headers),
	} {
		if r.Lost || r.Status != http.StatusOK {
			t.Fatalf("condition not established: an append to %s: %+v", path, r)
		}
	}
}

// send signs and sends a request once. A connection that ends before the whole
// answer arrived is an observation, not a failure.
func send(t *testing.T, lab *harness.Lab, method, path, body string, headers http.Header) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, []byte(body), time.Now().UTC(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s %s: %v", method, path, err)
		return reply{Lost: true}
	}
	answer, err := io.ReadAll(response.Body)
	if closeErr := response.Body.Close(); err == nil && closeErr != nil {
		t.Fatal(closeErr)
	}
	r := reply{Status: response.StatusCode, Body: string(answer), Lost: err != nil}
	t.Logf("%s %s: status %d %s, %d bytes, complete %t", method, path, r.Status, harness.S3ErrorCode(answer), len(r.Body), !r.Lost)
	return r
}
