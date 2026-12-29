package copy_in_place_loses_tail_test

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-copy"

// TestCopyInPlace reports whether a copy of an object onto itself destroys its data.
func TestCopyInPlace(t *testing.T) {
	// Given two objects, of which one was copied to another key. Both keep the data
	// after a pass of the garbage collection.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	data := bytes.Repeat([]byte("kept by the copy"), size/16)
	for _, key := range []string{"other", "itself"} {
		request(t, lab, key, data, nil)
	}
	request(t, lab, "copy", nil, http.Header{"X-Amz-Copy-Source": {"/" + bucket + "/other"}})
	collect(t, lab)
	o := observation{Source: read(t, lab, "other", data), Copy: read(t, lab, "copy", data), Before: read(t, lab, "itself", data)}

	// When the other object is copied onto itself with a new content type, and the
	// garbage collection runs again.
	request(t, lab, "itself", nil, http.Header{
		"X-Amz-Copy-Source": {"/" + bucket + "/itself"}, "X-Amz-Metadata-Directive": {"REPLACE"}, "Content-Type": {"text/plain"},
	})
	collect(t, lab)
	o.After = read(t, lab, "itself", data)

	// Then the object has lost its data on an affected version, and kept it on others.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func request(t *testing.T, lab *harness.Lab, key string, body []byte, headers http.Header) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, body, headers), http.StatusOK)
}

func collect(t *testing.T, lab *harness.Lab) {
	t.Helper()
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "gc", "process", "--include-all")
}

// read reads an object. The gateway can also end the answer early or send no more data
// until the client gives up after 30 seconds, which harness.S3Do does not allow.
func read(t *testing.T, lab *harness.Lab, key string, data []byte) object {
	t.Helper()
	path := "/" + bucket + "/" + key
	o := object{Head: harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, path, nil, nil).Code}
	get, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+path, nil)
	if err != nil {
		t.Fatal(err)
	}
	harness.S3Sign(get, lab.S3, nil, time.Now().UTC(), "s3")
	response, err := lab.S3.HTTP.Do(get)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	var stopped net.Error
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !(errors.As(err, &stopped) && stopped.Timeout()) {
		t.Fatal(err)
	}
	t.Logf("read %s: status %d, %d bytes, error: %v", key, response.StatusCode, len(body), err)
	o.Get, o.Length, o.Right = response.StatusCode, len(body), bytes.Equal(body, data)
	return o
}
