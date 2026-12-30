package copy_in_place_loses_tail_test

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-copy"
	// alone has only the object that is copied onto itself.
	alone = "tc-itself"
	pool  = "default.rgw.buckets.data"
)

// TestCopyInPlace reports whether a copy of an object onto itself destroys its data.
func TestCopyInPlace(t *testing.T) {
	// Given two objects, of which one was copied to another key. Both keep the data
	// after a pass of the garbage collection.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket, alone)
	data := bytes.Repeat([]byte("kept by the copy"), size/16)
	const other, copied, itself = "/" + bucket + "/other", "/" + bucket + "/copy", "/" + alone + "/itself"
	for _, path := range []string{other, itself} {
		request(t, lab, path, data, nil)
	}
	request(t, lab, copied, nil, http.Header{"X-Amz-Copy-Source": {other}})
	collect(t, lab)
	o := observation{Source: read(t, lab, other, data), Copy: read(t, lab, copied, data), Before: read(t, lab, itself, data)}
	tails := listed(t, lab, alone)
	o.Tails = existing(lab, tails)

	// When the other object is copied onto itself with a new content type, and the
	// garbage collection runs again.
	request(t, lab, itself, nil, http.Header{
		"X-Amz-Copy-Source": {itself}, "X-Amz-Metadata-Directive": {"REPLACE"}, "Content-Type": {"text/plain"},
	})
	collect(t, lab)
	o.After, o.Again = read(t, lab, itself, data), read(t, lab, other, data)
	o.Left = existing(lab, tails)

	// Then the RADOS objects with the data are gone on an affected version, and a read of the
	// object stops. Other versions have kept them.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func request(t *testing.T, lab *harness.Lab, path string, body []byte, headers http.Header) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, path, body, headers), http.StatusOK)
}

func collect(t *testing.T, lab *harness.Lab) {
	t.Helper()
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "gc", "process", "--include-all")
}

// listed returns the RADOS objects of the objects in a bucket that have the data behind the
// start, which is in an object of its own.
func listed(t *testing.T, lab *harness.Lab, bucket string) []string {
	t.Helper()
	names := strings.Fields(string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "radoslist", "--bucket", bucket)))
	return slices.DeleteFunc(names, func(name string) bool { return !strings.Contains(name, "__shadow_") })
}

// existing counts the RADOS objects that exist.
func existing(lab *harness.Lab, names []string) int {
	lab.T.Helper()
	stored, n := strings.Fields(lab.Exec("rados", "--pool", pool, "ls")), 0
	for _, name := range names {
		if slices.Contains(stored, name) {
			n++
		}
	}
	return n
}

// read reads an object. The gateway can also end the answer early or send no more data
// until the client gives up after 30 seconds, which harness.S3Do does not allow.
func read(t *testing.T, lab *harness.Lab, path string, data []byte) object {
	t.Helper()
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
	if err != nil && (lab.Ctx.Err() != nil || !errors.Is(err, io.ErrUnexpectedEOF) && !(errors.As(err, &stopped) && stopped.Timeout())) {
		t.Fatal(err)
	}
	t.Logf("read %s: status %d, %d bytes, error: %v", path, response.StatusCode, len(body), err)
	o.Get, o.Length, o.Right = response.StatusCode, len(body), bytes.HasPrefix(data, body)
	return o
}
