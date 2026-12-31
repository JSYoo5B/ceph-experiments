package bypass_gc_removes_shared_copy_tail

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
	// sources is the bucket with the sources.
	sources = "tc-sources"
	pool    = "default.rgw.buckets.data"
	size    = 10 << 20
)

var data = bytes.Repeat([]byte("shared by copies"), size/16)

func upload(lab *harness.Lab, name string) {
	lab.T.Helper()
	request(lab, "/"+sources+"/"+name, data, nil)
}

func createBucket(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	request(lab, "/"+bucket, nil, nil)
}

// copyInto copies a source into the bucket.
func copyInto(lab *harness.Lab, bucket, source string) {
	lab.T.Helper()
	request(lab, "/"+bucket+"/copy", nil, http.Header{"X-Amz-Copy-Source": {"/" + sources + "/" + source}})
}

// request sends a PUT request, which must succeed.
func request(lab *harness.Lab, path string, body []byte, headers http.Header) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, body, headers), http.StatusOK)
}

// sharedObjects returns the existing RADOS objects that belong to objects of both buckets.
// There must be some.
func sharedObjects(lab *harness.Lab, a, b string) []string {
	lab.T.Helper()
	shared := existing(lab, inBoth(listed(lab, a), listed(lab, b)))
	if len(shared) == 0 {
		lab.T.Fatal("condition not established: the copy shares no data with its source")
	}
	return shared
}

// listed returns the RADOS objects with data of the objects in a bucket.
func listed(lab *harness.Lab, bucket string) []string {
	lab.T.Helper()
	return strings.Fields(string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "radoslist", "--bucket", bucket)))
}

// existing returns the RADOS objects of the list that exist.
func existing(lab *harness.Lab, objects []string) []string {
	lab.T.Helper()
	return inBoth(objects, strings.Fields(lab.Exec("rados", "--pool", pool, "ls")))
}

func inBoth(names, other []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !slices.Contains(other, name) })
}

// object has the answers to a HEAD and a GET request. Length is the number of bytes that
// arrived, and Right tells whether the data begins with them.
type object struct {
	Head, Get, Length int
	Right             bool
}

var complete = object{Head: http.StatusOK, Get: http.StatusOK, Length: size, Right: true}

func requireComplete(t *testing.T, o object) {
	t.Helper()
	if o != complete {
		t.Fatalf("control not established: an object that must be complete: %+v", o)
	}
}

// read reads an object. The gateway can also end the answer early or send no more data
// until the client gives up after 30 seconds, which harness.S3Do does not allow.
func read(lab *harness.Lab, name string) object {
	t := lab.T
	t.Helper()
	path := "/" + sources + "/" + name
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
	t.Logf("read %s: status %d, %d bytes, error: %v", name, response.StatusCode, len(body), err)
	o.Get, o.Length, o.Right = response.StatusCode, len(body), bytes.HasPrefix(data, body)
	return o
}
