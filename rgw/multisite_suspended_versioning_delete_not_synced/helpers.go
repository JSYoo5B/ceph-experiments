package multisite_suspended_versioning_delete_not_synced

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const key, data = "/object", "replicated data"

// version is a version or a delete marker of the object. Null tells whether it has the ID
// "null".
type version struct {
	Marker, Null bool
}

func requireVersions(t *testing.T, got, want []version) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("control not established: the zone lists %+v after the delete, want %+v", got, want)
	}
}

// zone is one of the zones with a client for its gateway.
type zone struct {
	name string
	s3   harness.S3Client
}

func newZone(lab *harness.Lab, name string) zone {
	lab.T.Helper()
	return zone{name: name, s3: lab.S3Client(lab.Zone(name).Gateway)}
}

func (z zone) createBucket(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	z.must(lab, http.MethodPut, "/"+bucket, "", http.StatusOK)
}

func (z zone) setVersioning(lab *harness.Lab, bucket, status string) {
	lab.T.Helper()
	harness.RGWSetVersioning(lab.T, lab.Ctx, z.s3, bucket, status)
}

func (z zone) writeObject(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	z.must(lab, http.MethodPut, "/"+bucket+key, data, http.StatusOK)
}

func (z zone) deleteObject(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	z.must(lab, http.MethodDelete, "/"+bucket+key, "", http.StatusNoContent)
}

func (z zone) waitForBucket(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	z.waitFor(lab, "has the bucket "+bucket, func(ctx context.Context) (bool, error) {
		code, _, err := z.do(ctx, http.MethodHead, "/"+bucket, "")
		return code == http.StatusOK, err
	})
}

func (z zone) waitForVersioning(lab *harness.Lab, bucket, status string) {
	lab.T.Helper()
	z.waitFor(lab, "has the versioning "+status+" for "+bucket, func(ctx context.Context) (bool, error) {
		var got struct {
			Status string `xml:"Status"`
		}
		err := z.decode(ctx, "/"+bucket+"?versioning", &got)
		return got.Status == status, err
	})
}

func (z zone) waitForObject(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	z.waitFor(lab, "has the object of "+bucket, func(ctx context.Context) (bool, error) { return z.hasData(ctx, "/"+bucket+key) })
}

func (z zone) waitForNoObject(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	z.waitFor(lab, "does not return the deleted object of "+bucket, func(ctx context.Context) (bool, error) {
		code, _, err := z.do(ctx, http.MethodGet, "/"+bucket+key, "")
		return code == http.StatusNotFound, err
	})
}

// waitFor waits up to five minutes until done returns true. A request that fails counts as not
// ready.
func (z zone) waitFor(lab *harness.Lab, what string, done func(context.Context) (bool, error)) {
	lab.T.Helper()
	var last error
	_, err := harness.Poll(lab.Ctx, 5*time.Minute, time.Minute, time.Second, func(ctx context.Context) (bool, bool, error) {
		ok, err := done(ctx)
		last = err
		return ok, ok && err == nil, nil
	})
	if err != nil {
		lab.T.Fatalf("control not established: the %s zone %s: %v (last request: %v)", z.name, what, err, last)
	}
}

// versions returns the versions and markers of the bucket in their order.
func (z zone) versions(lab *harness.Lab, bucket string) []version {
	lab.T.Helper()
	var got struct {
		Elements []struct {
			XMLName xml.Name
			ID      string `xml:"VersionId"`
		} `xml:",any"`
	}
	if err := z.decode(lab.Ctx, "/"+bucket+"?versions", &got); err != nil {
		lab.T.Fatal(err)
	}
	var versions []version
	for _, e := range got.Elements {
		if e.XMLName.Local == "Version" || e.XMLName.Local == "DeleteMarker" {
			versions = append(versions, version{Marker: e.XMLName.Local == "DeleteMarker", Null: e.ID == "null"})
		}
	}
	lab.T.Logf("the %s zone lists %+v for %s", z.name, versions, bucket)
	return versions
}

// hasNullVersion tells whether the zone returns the data for the version ID "null".
func (z zone) hasNullVersion(lab *harness.Lab, bucket string) bool {
	lab.T.Helper()
	readable, err := z.hasData(lab.Ctx, "/"+bucket+key+"?versionId=null")
	if err != nil {
		lab.T.Fatal(err)
	}
	return readable
}

// hasData tells whether the zone returns the data of the object. Without the object it is
// false, and any other answer is an error. For a delete marker the status is 404 or 405.
func (z zone) hasData(ctx context.Context, path string) (bool, error) {
	code, body, err := z.do(ctx, http.MethodGet, path, "")
	switch {
	case err != nil:
		return false, err
	case code == http.StatusOK && string(body) == data:
		return true, nil
	case code == http.StatusNotFound || code == http.StatusMethodNotAllowed:
		return false, nil
	}
	return false, fmt.Errorf("GET %s in the %s zone: status %d %s, %d bytes", path, z.name, code, harness.S3ErrorCode(body), len(body))
}

// decode reads the document at path.
func (z zone) decode(ctx context.Context, path string, into any) error {
	code, body, err := z.do(ctx, http.MethodGet, path, "")
	if err == nil && code != http.StatusOK {
		err = fmt.Errorf("GET %s in the %s zone: status %d %s", path, z.name, code, harness.S3ErrorCode(body))
	}
	if err != nil {
		return err
	}
	return xml.Unmarshal(body, into)
}

// do sends a request. It does not end the test, so that a wait can use it.
func (z zone) do(ctx context.Context, method, path, body string) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, z.s3.Endpoint+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	harness.S3Sign(request, z.s3, []byte(body), time.Now().UTC(), "s3")
	response, err := z.s3.HTTP.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = response.Body.Close() }()
	got, err := io.ReadAll(response.Body)
	return response.StatusCode, got, err
}

// must sends a request that has to succeed with the status.
func (z zone) must(lab *harness.Lab, method, path, body string, want int) {
	lab.T.Helper()
	if code, got, err := z.do(lab.Ctx, method, path, body); err != nil || code != want {
		lab.T.Fatalf("%s %s in the %s zone: status %d %s, %v, want %d", method, path, z.name, code, harness.S3ErrorCode(got), err, want)
	}
}
