package bypass_gc_removes_shared_copy_tail_test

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

const sources = "tc-sources"

// TestBypassGC reports whether the removal of a bucket with a copy destroys the data of
// the source.
func TestBypassGC(t *testing.T) {
	// Given two objects with a copy in a bucket of its own each. One source keeps its
	// data when the bucket of its copy is removed through the garbage collection.
	lab := harness.Start(t)
	lab.OwnBuckets(sources)
	data := bytes.Repeat([]byte("shared by copies"), size/16)
	for _, name := range []string{"collected", "bypassed"} {
		request(t, lab, http.MethodPut, "/"+sources+"/"+name, data, nil)
		request(t, lab, http.MethodPut, "/tc-"+name, nil, nil)
		request(t, lab, http.MethodPut, "/tc-"+name+"/copy", nil, http.Header{"X-Amz-Copy-Source": {"/" + sources + "/" + name}})
	}
	o := observation{Before: read(t, lab, "bypassed", data)}
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "rm", "--bucket", "tc-collected", "--purge-objects")
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "gc", "process", "--include-all")
	o.Collected = read(t, lab, "collected", data)

	// When the bucket of the other copy is removed without the garbage collection.
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "rm", "--bucket", "tc-bypassed", "--purge-objects", "--bypass-gc")
	o.Bypassed = read(t, lab, "bypassed", data)

	// Then the source has lost its data on an affected version, and kept it on a fixed
	// one.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func request(t *testing.T, lab *harness.Lab, method, path string, body []byte, headers http.Header) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, path, body, headers), http.StatusOK)
}

// read reads a source. The gateway can also end the answer early or send no more data
// until the client gives up after 30 seconds, which harness.S3Do does not allow.
func read(t *testing.T, lab *harness.Lab, name string, data []byte) source {
	t.Helper()
	path := "/" + sources + "/" + name
	s := source{Head: harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, path, nil, nil).Code}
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
	t.Logf("read %s: status %d, %d bytes, error: %v", name, response.StatusCode, len(body), err)
	s.Get, s.Length, s.Right = response.StatusCode, len(body), bytes.Equal(body, data)
	return s
}
