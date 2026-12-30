package olh_rollback_changes_mtime_test

import (
	"context"
	"encoding/xml"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// TestFailedWrite reports whether a failed upload changes the time of the object that the
// key already has.
func TestFailedWrite(t *testing.T) {
	// Given an object from the time before the bucket had versioning. The object and the
	// index have the same time.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.S3Require(t, put(t, lab, "object"), http.StatusOK)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	before := readTimes(t, lab)
	if !before.Object.Equal(before.Index) {
		t.Fatalf("control not established: the times before the failed upload: %+v", before)
	}

	// When an upload of the key fails after it has marked the object.
	time.Sleep(time.Until(before.Object.Add(3 * time.Second)))
	inject(t, lab, "5", http.StatusInternalServerError)
	if r := put(t, lab, "object"); r.Code != http.StatusInternalServerError {
		t.Fatalf("condition not established: the upload with the injected error: status %d", r.Code)
	}
	inject(t, lab, "0", http.StatusOK)
	after := readTimes(t, lab)

	// Then the object of an affected version has a new time, and that of a fixed one still
	// has the first.
	lab.Report(judge(before, after))
}

func put(t *testing.T, lab *harness.Lab, key string) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte("data"), nil)
}

// inject sets the error of the gateway, and waits until uploads of another key give the
// status.
func inject(t *testing.T, lab *harness.Lab, value string, status int) {
	t.Helper()
	lab.Exec("ceph", "config", "set", "client.admin", "rgw_debug_inject_set_olh_err", value)
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (int, bool, error) {
		code := put(t, lab, "probe").Code
		return code, code == status, nil
	})
	if err != nil {
		t.Fatalf("condition not established: uploads with the injected error %s: status %d, want %d: %v", value, last.Value, status, err)
	}
}

// readTimes reads the time of the version null from the object and from the index.
func readTimes(t *testing.T, lab *harness.Lab) times {
	t.Helper()
	head := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodHead, "/"+bucket+"/object?versionId=null", nil, nil)
	harness.S3Require(t, head, http.StatusOK)
	object, err := http.ParseTime(head.Headers.Get("Last-Modified"))
	if err != nil {
		t.Fatal(err)
	}
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/"+bucket+"?prefix=object&versions=", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var list struct {
		Version []struct {
			VersionID    string `xml:"VersionId"`
			LastModified time.Time
		}
	}
	if err := xml.Unmarshal(r.Body, &list); err != nil || len(list.Version) != 1 || list.Version[0].VersionID != "null" {
		t.Fatalf("condition not established: the versions of the key (%v): %s", err, r.Body)
	}
	// HeadObject gives whole seconds.
	x := times{Object: object.UTC(), Index: list.Version[0].LastModified.UTC().Truncate(time.Second)}
	t.Logf("%+v", x)
	return x
}
