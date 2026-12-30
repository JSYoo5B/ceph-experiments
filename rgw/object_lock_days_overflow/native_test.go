package object_lock_days_overflow_test

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket   = "/tc-lock-days"
	nearDays = 10
	// farDays needs more than 31 bits of seconds. It ends before 2106, where
	// another defect cuts the date.
	farDays = 25000
)

// TestObjectLockDays reports whether a long default retention wraps into the
// past, so that a locked version can be deleted.
func TestObjectLockDays(t *testing.T) {
	// Given a bucket with object lock whose default rule protects a new version
	// for ten days.
	lab := harness.Start(t)
	// The bucket goes with the cluster: its locked versions cannot be deleted.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil,
		http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}}), http.StatusOK)
	if got := storeAndDelete(t, lab, "/near", nearDays); !got.kept(nearDays) {
		t.Fatalf("control not established: a version locked for %d days: %+v", nearDays, got)
	}

	// When the rule has 25000 days and a new version is deleted.
	got := storeAndDelete(t, lab, "/far", farDays)

	// Then an affected version computes a date that has passed and deletes the
	// version, and a fixed one keeps it.
	lab.Report(judge(got))
}

// storeAndDelete sets the default retention, stores an object at key, reads its
// retention, deletes the version by its ID and looks for it.
func storeAndDelete(t *testing.T, lab *harness.Lab, key string, days int) outcome {
	t.Helper()
	do := func(method, path string, payload string) harness.S3Response {
		return harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, path, []byte(payload), nil)
	}
	rule := fmt.Sprintf("<ObjectLockConfiguration><ObjectLockEnabled>Enabled</ObjectLockEnabled><Rule><DefaultRetention><Mode>COMPLIANCE</Mode><Days>%d</Days></DefaultRetention></Rule></ObjectLockConfiguration>", days)
	harness.S3Require(t, do(http.MethodPut, bucket+"?object-lock", rule), http.StatusOK)

	o := outcome{Stored: time.Now()}
	stored := do(http.MethodPut, bucket+key, "bytes")
	harness.S3Require(t, stored, http.StatusOK)
	version := url.QueryEscape(stored.Headers.Get("X-Amz-Version-Id"))
	if version == "" {
		t.Fatalf("%s has no version ID", key)
	}

	read := do(http.MethodGet, bucket+key+"?retention&versionId="+version, "")
	harness.S3Require(t, read, http.StatusOK)
	var retention struct {
		Mode            string
		RetainUntilDate time.Time
	}
	if err := xml.Unmarshal(read.Body, &retention); err != nil || retention.Mode != "COMPLIANCE" {
		t.Fatalf("retention of %s: %+v, %v", key, retention, err)
	}
	o.Until = retention.RetainUntilDate

	deleted := do(http.MethodDelete, bucket+key+"?versionId="+version, "")
	after := do(http.MethodGet, bucket+key+"?versionId="+version, "")
	harness.S3Require(t, after, http.StatusOK, http.StatusNotFound)
	o.Delete, o.Code, o.Exists = deleted.Code, harness.S3ErrorCode(deleted.Body), after.Code == http.StatusOK
	t.Logf("%s with %d days: %+v", key, days, o)
	return o
}
