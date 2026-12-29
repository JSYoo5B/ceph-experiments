package multisite_suspended_versioning_delete_not_synced_test

import (
	"context"
	"encoding/xml"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	first, second    = "first", "second"
	suspended, never = "tc-suspended", "tc-never"
	key, data        = "/object", "replicated data"
)

// TestSuspendedDeleteSync reports whether the second zone keeps an object that was
// deleted in the first one while versioning is suspended.
func TestSuspendedDeleteSync(t *testing.T) {
	// Given an object in a bucket with suspended versioning and one in a bucket that
	// never had versioning, which both zones have.
	lab := harness.Start(t)
	buckets := []string{suspended, never}
	for _, bucket := range buckets {
		createBucket(t, lab, bucket)
	}
	source := lab.S3Client(lab.Zone(first).Gateway)
	harness.RGWSetVersioning(t, lab.Ctx, source, suspended, "Enabled")
	harness.RGWSetVersioning(t, lab.Ctx, source, suspended, "Suspended")
	waitFor(t, lab, "versioning is suspended in the second zone", func() bool {
		var got struct {
			Status string `xml:"Status"`
		}
		decode(t, do(t, lab, second, http.MethodGet, "/"+suspended+"?versioning", "", nil), &got)
		return got.Status == "Suspended"
	})
	for _, bucket := range buckets {
		harness.S3Require(t, do(t, lab, first, http.MethodPut, "/"+bucket+key, data, nil), http.StatusOK)
	}
	for _, bucket := range buckets {
		waitFor(t, lab, "the second zone has the object of "+bucket, func() bool { return read(t, lab, second, bucket+key) == http.StatusOK })
	}

	// When both are deleted without a version ID in the first zone, and the second one
	// does not return them either.
	for _, bucket := range buckets {
		harness.S3Require(t, do(t, lab, first, http.MethodDelete, "/"+bucket+key, "", nil), http.StatusNoContent)
	}
	for _, bucket := range buckets {
		waitFor(t, lab, "the delete reaches the second zone for "+bucket, func() bool { return read(t, lab, second, bucket+key) == http.StatusNotFound })
	}

	// Then the second zone of an affected version has a marker with a new ID above the
	// object. With a fixed one it has the same marker as the first zone.
	o := observation{
		First: list(t, lab, first, suspended), Second: list(t, lab, second, suspended),
		Never:    append(list(t, lab, first, never), list(t, lab, second, never)...),
		Readable: read(t, lab, second, suspended+key+"?versionId=null") == http.StatusOK,
	}
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func read(t *testing.T, lab *harness.Lab, zone, path string) int {
	t.Helper()
	return do(t, lab, zone, http.MethodGet, "/"+path, "", nil).Code
}

// list returns the versions and markers of a bucket in their order.
func list(t *testing.T, lab *harness.Lab, zone, bucket string) []version {
	t.Helper()
	var got struct {
		Elements []struct {
			XMLName xml.Name
			ID      string `xml:"VersionId"`
		} `xml:",any"`
	}
	decode(t, do(t, lab, zone, http.MethodGet, "/"+bucket+"?versions", "", nil), &got)
	var versions []version
	for _, e := range got.Elements {
		if e.XMLName.Local == "Version" || e.XMLName.Local == "DeleteMarker" {
			versions = append(versions, version{Marker: e.XMLName.Local == "DeleteMarker", Null: e.ID == "null"})
		}
	}
	return versions
}

func decode(t *testing.T, r harness.S3Response, into any) {
	t.Helper()
	harness.S3Require(t, r, http.StatusOK)
	if err := xml.Unmarshal(r.Body, into); err != nil {
		t.Fatal(err)
	}
}

// createBucket creates the bucket in the first zone and waits until the second one has
// it.
func createBucket(t *testing.T, lab *harness.Lab, bucket string) {
	t.Helper()
	harness.S3Require(t, do(t, lab, first, http.MethodPut, "/"+bucket, "", nil), http.StatusOK)
	waitFor(t, lab, "the second zone has the bucket "+bucket, func() bool {
		return do(t, lab, second, http.MethodHead, "/"+bucket, "", nil).Code == http.StatusOK
	})
}

func waitFor(t *testing.T, lab *harness.Lab, what string, done func() bool) {
	t.Helper()
	_, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, time.Second, func(context.Context) (bool, bool, error) {
		ok := done()
		return ok, ok, nil
	})
	if err != nil {
		t.Fatalf("control not established: %s: %v", what, err)
	}
}

func do(t *testing.T, lab *harness.Lab, zone, method, path, body string, headers http.Header) harness.S3Response {
	t.Helper()
	return harness.S3Do(t, lab.Ctx, lab.S3Client(lab.Zone(zone).Gateway), "s3", method, path, []byte(body), headers)
}
