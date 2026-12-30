package upload_part_copy_bad_source_abort_test

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-part-copy"

// TestPartCopyPercentName reports whether UploadPartCopy from an object with a
// percent sign in its name aborts the gateway.
func TestPartCopyPercentName(t *testing.T) {
	// Given two objects with the same bytes, "plain.txt" and "anyname%.txt". A
	// part copied from the first one completes an upload.
	lab := harness.Start(t)
	// The bucket goes with the cluster: an aborted gateway cannot purge it.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	data := []byte("bytes of the source")
	for _, name := range []string{"/plain.txt", "/anyname%25.txt"} {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+name, data, nil), http.StatusOK)
	}
	if r := copyPart(t, lab, "/control", "/plain.txt"); !r.copied(data) {
		t.Fatalf("control not established: a part copied from a plain name: %+v", r)
	}

	// When a part is copied from the second one, whose URL encoded name is
	// "anyname%25.txt".
	r := copyPart(t, lab, "/target", "/anyname%25.txt")

	// Then an affected gateway aborts on the name that it decoded twice, and a
	// fixed one copies the part and keeps serving.
	lab.Report(judge(r, data, readGateway(t, lab, r), get(t, lab, "/plain.txt")))
}

// copyPart copies the object with the URL encoded name source as the only part
// of a new upload of key, completes it and reads the object.
func copyPart(t *testing.T, lab *harness.Lab, key, source string) reply {
	t.Helper()
	upload := harness.S3StartUpload(t, lab.Ctx, lab.S3, bucket+key, nil)
	r := send(t, lab, http.MethodPut, upload.URL+"&partNumber=1", http.Header{"X-Amz-Copy-Source": {bucket + source}})
	if r.Lost || r.Status != http.StatusOK {
		return r
	}
	var part struct{ ETag string }
	if err := xml.Unmarshal(r.Body, &part); err != nil || part.ETag == "" {
		t.Fatalf("part copied from %s: no ETag (%v)", source, err)
	}
	document := "<CompleteMultipartUpload><Part><PartNumber>1</PartNumber><ETag>" + part.ETag + "</ETag></Part></CompleteMultipartUpload>"
	done := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPost, upload.URL, []byte(document), nil)
	harness.S3Require(t, done, http.StatusOK)
	if result, err := harness.S3ClassifyResultBody(done.Body, "CompleteMultipartUploadResult"); err != nil || result.Error {
		t.Fatalf("complete %s: %+v %v", key, result, err)
	}
	return get(t, lab, key)
}

func get(t *testing.T, lab *harness.Lab, key string) reply {
	t.Helper()
	return send(t, lab, http.MethodGet, bucket+key, nil)
}

// send sends a signed request without a payload. Unlike harness.S3Do it returns
// a lost connection.
func send(t *testing.T, lab *harness.Lab, method, path string, headers http.Header) reply {
	t.Helper()
	request, err := http.NewRequestWithContext(lab.Ctx, method, lab.S3.Endpoint+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	for name, values := range headers {
		request.Header[name] = values
	}
	harness.S3Sign(request, lab.S3, nil, time.Now(), "s3")
	response, err := lab.S3.HTTP.Do(request)
	if lab.Ctx.Err() != nil {
		t.Fatal(lab.Ctx.Err())
	}
	if err != nil {
		t.Logf("%s %v: %v", method, headers, err)
		return reply{Lost: true}
	}
	body, err := io.ReadAll(response.Body)
	if err := errors.Join(err, response.Body.Close()); err != nil {
		t.Fatal(err)
	}
	r := reply{Status: response.StatusCode, Code: harness.S3ErrorCode(body), Body: bytes.TrimSpace(body)}
	t.Logf("%s %v: status %d %s", method, headers, r.Status, r.Code)
	return r
}

// readGateway reads the state and the log of the gateway. radosgw is the first
// process of its container, so the container stops with it. After a lost
// connection it gets a minute to write its report and end.
func readGateway(t *testing.T, lab *harness.Lab, r reply) gateway {
	t.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && r.Lost && state.Running && time.Now().Before(deadline); {
		time.Sleep(time.Second)
		state, err = lab.Gateway.State(lab.Ctx)
	}
	if err != nil {
		t.Fatal(err)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	g := gateway{Running: state.Running, Crash: crashReport(string(log))}
	t.Logf("gateway running %t, exit code %d, crash report:\n%s", g.Running, state.ExitCode, g.Crash)
	return g
}
