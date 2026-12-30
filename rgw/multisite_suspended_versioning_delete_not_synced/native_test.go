package multisite_suspended_versioning_delete_not_synced_test

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"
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
	z := zones{first: lab.S3Client(lab.Zone(first).Gateway), second: lab.S3Client(lab.Zone(second).Gateway)}
	buckets := []string{suspended, never}
	for _, bucket := range buckets {
		createBucket(t, lab, z, bucket)
	}
	harness.RGWSetVersioning(t, lab.Ctx, z[first], suspended, "Enabled")
	harness.RGWSetVersioning(t, lab.Ctx, z[first], suspended, "Suspended")
	waitFor(t, lab, "versioning is suspended in the second zone", func(ctx context.Context) (bool, error) {
		var got struct {
			Status string `xml:"Status"`
		}
		err := z.decode(ctx, second, "/"+suspended+"?versioning", &got)
		return got.Status == "Suspended", err
	})
	for _, bucket := range buckets {
		z.must(t, lab, first, http.MethodPut, "/"+bucket+key, data, nil, http.StatusOK)
	}
	for _, bucket := range buckets {
		waitFor(t, lab, "the second zone has the object of "+bucket, func(ctx context.Context) (bool, error) { return z.hasData(ctx, second, "/"+bucket+key) })
	}

	// When both are deleted without a version ID in the first zone, and the second one
	// does not return them either.
	for _, bucket := range buckets {
		z.must(t, lab, first, http.MethodDelete, "/"+bucket+key, "", nil, http.StatusNoContent)
	}
	for _, bucket := range buckets {
		waitFor(t, lab, "the delete reaches the second zone for "+bucket, func(ctx context.Context) (bool, error) {
			code, _, err := z.do(ctx, second, http.MethodGet, "/"+bucket+key, "", nil)
			return code == http.StatusNotFound, err
		})
	}

	// Then the second zone of an affected version has a marker with a new ID above the
	// object. With a fixed one it has the same marker as the first zone.
	o := observation{
		First: z.list(t, lab, first, suspended), Second: z.list(t, lab, second, suspended),
		Never: append(z.list(t, lab, first, never), z.list(t, lab, second, never)...),
	}
	var err error
	if o.Readable, err = z.hasData(lab.Ctx, second, "/"+suspended+key+"?versionId=null"); err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

// hasData reports whether a zone returns the data of the object. Without the object it is
// false, and any other answer is an error. For a delete marker the status is 404 or 405.
func (z zones) hasData(ctx context.Context, zone, path string) (bool, error) {
	code, body, err := z.do(ctx, zone, http.MethodGet, path, "", nil)
	switch {
	case err != nil:
		return false, err
	case code == http.StatusOK && string(body) == data:
		return true, nil
	case code == http.StatusNotFound || code == http.StatusMethodNotAllowed:
		return false, nil
	}
	return false, fmt.Errorf("GET %s in the zone %s: status %d %s, %d bytes", path, zone, code, harness.S3ErrorCode(body), len(body))
}

// list returns the versions and markers of a bucket in their order.
func (z zones) list(t *testing.T, lab *harness.Lab, zone, bucket string) []version {
	t.Helper()
	var got struct {
		Elements []struct {
			XMLName xml.Name
			ID      string `xml:"VersionId"`
		} `xml:",any"`
	}
	if err := z.decode(lab.Ctx, zone, "/"+bucket+"?versions", &got); err != nil {
		t.Fatal(err)
	}
	var versions []version
	for _, e := range got.Elements {
		if e.XMLName.Local == "Version" || e.XMLName.Local == "DeleteMarker" {
			versions = append(versions, version{Marker: e.XMLName.Local == "DeleteMarker", Null: e.ID == "null"})
		}
	}
	return versions
}

// decode reads the document at path.
func (z zones) decode(ctx context.Context, zone, path string, into any) error {
	code, body, err := z.do(ctx, zone, http.MethodGet, path, "", nil)
	if err == nil && code != http.StatusOK {
		err = fmt.Errorf("GET %s in the zone %s: status %d %s", path, zone, code, harness.S3ErrorCode(body))
	}
	if err != nil {
		return err
	}
	return xml.Unmarshal(body, into)
}

// createBucket creates the bucket in the first zone and waits until the second one has
// it.
func createBucket(t *testing.T, lab *harness.Lab, z zones, bucket string) {
	t.Helper()
	z.must(t, lab, first, http.MethodPut, "/"+bucket, "", nil, http.StatusOK)
	waitFor(t, lab, "the second zone has the bucket "+bucket, func(ctx context.Context) (bool, error) {
		code, _, err := z.do(ctx, second, http.MethodHead, "/"+bucket, "", nil)
		return code == http.StatusOK, err
	})
}

// waitFor waits until done reports true. A request that fails counts as not ready.
func waitFor(t *testing.T, lab *harness.Lab, what string, done func(context.Context) (bool, error)) {
	t.Helper()
	var last error
	_, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, time.Second, func(ctx context.Context) (bool, bool, error) {
		ok, err := done(ctx)
		last = err
		return ok, ok && err == nil, nil
	})
	if err != nil {
		t.Fatalf("control not established: %s: %v (last request: %v)", what, err, last)
	}
}

// zones has a client for the gateway of each zone.
type zones map[string]harness.S3Client

// do sends a request to a zone. It does not end the test, so a probe can use it.
func (z zones) do(ctx context.Context, zone, method, path, body string, headers http.Header) (int, []byte, error) {
	client := z[zone]
	request, err := http.NewRequestWithContext(ctx, method, client.Endpoint+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	maps.Copy(request.Header, headers)
	harness.S3Sign(request, client, []byte(body), time.Now().UTC(), "s3")
	response, err := client.HTTP.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	got, err := io.ReadAll(response.Body)
	return response.StatusCode, got, err
}

// must sends a request that has to succeed with the status.
func (z zones) must(t *testing.T, lab *harness.Lab, zone, method, path, body string, headers http.Header, want int) {
	t.Helper()
	if code, got, err := z.do(lab.Ctx, zone, method, path, body, headers); err != nil || code != want {
		t.Fatalf("%s %s in the zone %s: status %d %s, %v, want %d", method, path, zone, code, harness.S3ErrorCode(got), err, want)
	}
}
