package upload_part_copy_bad_source_abort

import (
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-part-copy"
	// data is what every source has.
	data = "bytes of the source"
)

// reply is the answer to a request, or Lost if the connection ended without one.
type reply struct {
	Status int
	Code   string
	Body   string
	Lost   bool
}

func (r reply) hasData() bool { return r.Status == http.StatusOK && r.Body == data }

func requireCopied(t *testing.T, r reply) {
	t.Helper()
	if !r.hasData() {
		t.Fatalf("control not established: a part copied from a plain name: %+v", r)
	}
}

// createBucket creates the bucket, which goes with the cluster, because an aborted gateway
// cannot purge it.
func createBucket(lab *harness.Lab) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
}

// store stores data as the object with the URL encoded name.
func store(lab *harness.Lab, name string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+name, []byte(data), nil), http.StatusOK)
}

// copyAsOnlyPart copies the object with the URL encoded name source as the only part of a
// new upload, completes it and returns the new object. If the copy of the part fails, it
// returns the answer to that.
func copyAsOnlyPart(lab *harness.Lab, source, destination string) reply {
	lab.T.Helper()
	upload := harness.S3StartUpload(lab.T, lab.Ctx, lab.S3, bucket+destination, nil)
	r := send(lab, http.MethodPut, upload.URL+"&partNumber=1", http.Header{"X-Amz-Copy-Source": {bucket + source}})
	if r.Status != http.StatusOK {
		return r
	}
	var part struct{ ETag string }
	if err := xml.Unmarshal([]byte(r.Body), &part); err != nil || part.ETag == "" {
		lab.T.Fatalf("part copied from %s: no ETag (%v)", source, err)
	}
	document := "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + part.ETag + "</ETag></Part></CompleteMultipartUpload>"
	done := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPost, upload.URL, []byte(document), nil)
	harness.S3Require(lab.T, done, http.StatusOK)
	// An error can also follow the status 200.
	var result struct{ XMLName xml.Name }
	if err := xml.Unmarshal(done.Body, &result); err != nil || result.XMLName.Local != "CompleteMultipartUploadResult" {
		lab.T.Fatalf("complete %s: %q %v", destination, done.Body, err)
	}
	return get(lab, destination)
}

func get(lab *harness.Lab, name string) reply {
	lab.T.Helper()
	return send(lab, http.MethodGet, bucket+name, nil)
}

// send sends a signed request without a payload. Unlike harness.S3Do it returns a lost
// connection.
func send(lab *harness.Lab, method, path string, headers http.Header) reply {
	lab.T.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		lab.T.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		lab.T.Logf("%s %v: %v", method, headers, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		lab.T.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body), Body: string(body)}
	lab.T.Logf("%s %v: status %d %s", method, headers, r.Status, r.Code)
	return r
}
