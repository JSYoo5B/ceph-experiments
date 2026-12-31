package object_lock_date_past_2106

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// answer is the status of a deletion and its error code.
type answer struct {
	Status int
	Code   string
}

var (
	deleted = answer{Status: http.StatusNoContent}
	refused = answer{http.StatusForbidden, "AccessDenied"}
)

// createBucketWithObjectLock creates a bucket that goes with the cluster, because its locked
// versions cannot be deleted.
func createBucketWithObjectLock(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil,
		http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}}), http.StatusOK)
}

// version is one version of an object.
type version struct{ path, id string }

// url returns the URL of a request about the version. The parameter comes before its ID.
func (v version) url(parameter string) string { return v.path + "?" + parameter + "versionId=" + v.id }

// storeLocked stores an object that is locked in the mode until the date.
func storeLocked(lab *harness.Lab, bucket, mode string, until time.Time) version {
	lab.T.Helper()
	path := bucket + "/object"
	stored := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, nil, http.Header{
		"X-Amz-Object-Lock-Mode":              {mode},
		"X-Amz-Object-Lock-Retain-Until-Date": {until.Format(time.RFC3339)},
	})
	harness.S3Require(lab.T, stored, http.StatusOK)
	id := url.QueryEscape(stored.Headers.Get("X-Amz-Version-Id"))
	if id == "" {
		lab.T.Fatalf("%s has no version ID", path)
	}
	return version{path, id}
}

// readLockDate returns the date that the version shows, and requires the mode.
func readLockDate(lab *harness.Lab, v version, mode string) time.Time {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, v.url("retention&"), nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var retention struct {
		Mode            string
		RetainUntilDate time.Time
	}
	if err := xml.Unmarshal(r.Body, &retention); err != nil || retention.Mode != mode {
		lab.T.Fatalf("retention of %s: %+v, %v", v.path, retention, err)
	}
	lab.T.Logf("%s is locked until %s", v.path, retention.RetainUntilDate)
	return retention.RetainUntilDate
}

// deleteVersion deletes the version by its ID, without a header that bypasses the lock.
func deleteVersion(lab *harness.Lab, v version) answer {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodDelete, v.url(""), nil, nil)
	a := answer{Status: r.Code, Code: harness.S3ErrorCode(r.Body)}
	lab.T.Logf("deletion of the version of %s: %+v", v.path, a)
	return a
}

func versionExists(lab *harness.Lab, v version) bool {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, v.url(""), nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK, http.StatusNotFound)
	return r.Code == http.StatusOK
}

func requireDate(t *testing.T, got, want time.Time) {
	t.Helper()
	if !got.Equal(want) {
		t.Fatalf("control not established: the version is locked until %s, want %s", got, want)
	}
}

func requireKept(t *testing.T, a answer, exists bool) {
	t.Helper()
	if a != refused || !exists {
		t.Fatalf("control not established: a deletion of the locked version: %+v, exists %t", a, exists)
	}
}
