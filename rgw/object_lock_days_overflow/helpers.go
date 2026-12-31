package object_lock_days_overflow

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// createLockedBucket creates a bucket with object lock. It goes away with the cluster,
// because its locked versions cannot be deleted.
func createLockedBucket(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket, nil,
		http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}}), http.StatusOK)
}

func setDefaultRetention(lab *harness.Lab, bucket, mode string, days int) {
	lab.T.Helper()
	rule := fmt.Sprintf("<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Mode>%s</Mode><Days>%d</Days></DefaultRetention></Rule></ObjectLockConfiguration>", mode, days)
	harness.S3Require(lab.T, request(lab, http.MethodPut, "/"+bucket+"?object-lock", rule), http.StatusOK)
}

// objectVersion is a version of an object.
type objectVersion struct{ path, id string }

func (v objectVersion) query() string { return "versionId=" + url.QueryEscape(v.id) }

func storeVersion(lab *harness.Lab, bucket string) objectVersion {
	lab.T.Helper()
	v := objectVersion{path: "/" + bucket + "/object"}
	stored := request(lab, http.MethodPut, v.path, "bytes")
	harness.S3Require(lab.T, stored, http.StatusOK)
	if v.id = stored.Headers.Get("X-Amz-Version-Id"); v.id == "" {
		lab.T.Fatalf("condition not established: %s has no version ID", v.path)
	}
	return v
}

// readRetention returns the end of the retention, which must have the mode.
func readRetention(lab *harness.Lab, v objectVersion, mode string) time.Time {
	lab.T.Helper()
	read := request(lab, http.MethodGet, v.path+"?retention&"+v.query(), "")
	harness.S3Require(lab.T, read, http.StatusOK)
	var retention struct {
		Mode            string
		RetainUntilDate time.Time
	}
	if err := xml.Unmarshal(read.Body, &retention); err != nil || retention.Mode != mode {
		lab.T.Fatalf("condition not established: the retention of %s: %+v, %v", v.path, retention, err)
	}
	return retention.RetainUntilDate
}

// answer is the status of an answer and the S3 code of an error.
type answer struct {
	Status int
	Code   string
}

var refused = answer{Status: http.StatusForbidden, Code: "AccessDenied"}

func deleteVersion(lab *harness.Lab, v objectVersion) answer {
	lab.T.Helper()
	deleted := request(lab, http.MethodDelete, v.path+"?"+v.query(), "")
	return answer{Status: deleted.Code, Code: harness.S3ErrorCode(deleted.Body)}
}

func versionExists(lab *harness.Lab, v objectVersion) bool {
	lab.T.Helper()
	read := request(lab, http.MethodGet, v.path+"?"+v.query(), "")
	harness.S3Require(lab.T, read, http.StatusOK, http.StatusNotFound)
	return read.Code == http.StatusOK
}

// near tells whether two times differ by at most the tolerance.
func near(a, b time.Time, tolerance time.Duration) bool { return a.Sub(b).Abs() <= tolerance }

func requireKept(t *testing.T, kept bool) {
	t.Helper()
	if !kept {
		t.Fatal("control not established: the version is not kept until the right date")
	}
}

func request(lab *harness.Lab, method, path, payload string) harness.S3Response {
	lab.T.Helper()
	return harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, path, []byte(payload), nil)
}
