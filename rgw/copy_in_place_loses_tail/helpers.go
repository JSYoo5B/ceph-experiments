package copy_in_place_loses_tail

import (
	"bytes"
	"errors"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "default.rgw.buckets.data"

// data is the content of the objects. RGW stores the first 4 MiB in the head object and the
// rest in tail objects.
var data = bytes.Repeat([]byte("kept by the copy"), 10<<20/16)

func put(lab *harness.Lab, path string, body []byte, headers http.Header) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, body, headers), http.StatusOK)
}

func collectGarbage(lab *harness.Lab) {
	lab.T.Helper()
	harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "gc", "process", "--include-all")
}

// listTails returns the tail objects of the objects in a bucket, which must have some.
func listTails(lab *harness.Lab, bucket string) []string {
	lab.T.Helper()
	names := strings.Fields(string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "radoslist", "--bucket", bucket)))
	tails := existing(lab, slices.DeleteFunc(names, func(name string) bool { return !strings.Contains(name, "__shadow_") }))
	if len(tails) == 0 {
		lab.T.Fatalf("condition not established: the object in %s has no tail objects", bucket)
	}
	return tails
}

// existing returns those of the RADOS objects that exist.
func existing(lab *harness.Lab, names []string) []string {
	lab.T.Helper()
	stored := strings.Fields(lab.Exec("rados", "--pool", pool, "ls"))
	var found []string
	for _, name := range names {
		if slices.Contains(stored, name) {
			found = append(found, name)
		}
	}
	return found
}

// object has the answers to a HEAD and a GET request. Length is the number of bytes that
// arrived, and Right tells whether the data begins with them.
type object struct {
	Head, Get, Length int
	Right             bool
}

var complete = object{Head: http.StatusOK, Get: http.StatusOK, Length: len(data), Right: true}

// cutShort reports whether the object is there, but only the start of its data arrived.
func (o object) cutShort() bool {
	return o.Head == http.StatusOK && o.Get == http.StatusOK && o.Right && o.Length < len(data)
}

// read reads an object. The gateway can also end the answer early or send no more data
// until the client gives up after 30 seconds, which harness.S3Do does not allow.
func read(lab *harness.Lab, path string) object {
	lab.T.Helper()
	o := object{Head: harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodHead, path, nil, nil).Code}
	get, err := http.NewRequestWithContext(lab.Ctx, http.MethodGet, lab.S3.Endpoint+path, nil)
	if err != nil {
		lab.T.Fatal(err)
	}
	harness.S3Sign(get, lab.S3, nil, time.Now().UTC(), "s3")
	response, err := lab.S3.HTTP.Do(get)
	if err != nil {
		lab.T.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	var stopped net.Error
	if err != nil && (lab.Ctx.Err() != nil || !errors.Is(err, io.ErrUnexpectedEOF) && !(errors.As(err, &stopped) && stopped.Timeout())) {
		lab.T.Fatal(err)
	}
	lab.T.Logf("read %s: status %d, %d bytes, error: %v", path, response.StatusCode, len(body), err)
	o.Get, o.Length, o.Right = response.StatusCode, len(body), bytes.HasPrefix(data, body)
	return o
}

func requireComplete(lab *harness.Lab, path string) {
	lab.T.Helper()
	if o := read(lab, path); o != complete {
		lab.T.Fatalf("control not established: %s: %+v, want %+v", path, o, complete)
	}
}
