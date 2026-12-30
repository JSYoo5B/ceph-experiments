package object_lock_date_past_2106_test

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-lock-date"

// farDate needs more than 32 bits of seconds.
var farDate = time.Date(2124, time.January, 1, 0, 0, 0, 0, time.UTC)

// TestObjectLockDate reports whether a compliance retention until 2124 is
// stored as a date in the past, so that the version can be deleted.
func TestObjectLockDate(t *testing.T) {
	// Given a bucket with object lock that keeps the date of a version locked
	// for three years and refuses to delete it.
	lab := harness.Start(t)
	createLockedBucket(t, lab)
	near := time.Now().UTC().AddDate(3, 0, 0).Truncate(time.Second)
	if got := lockAndDelete(t, lab, "/near", near); !got.kept(near) {
		t.Fatalf("control not established: a version locked until %s: %+v", near, got)
	}

	// When a version is locked until 2124 and then deleted.
	got := lockAndDelete(t, lab, "/far", farDate)

	// Then an affected version stores a date in the past and deletes it, and a
	// fixed one keeps the date and refuses.
	lab.Report(judge(got, time.Now()))
}

// createLockedBucket creates the bucket with object lock. The bucket goes with
// the cluster, because its locked versions cannot be deleted.
func createLockedBucket(t *testing.T, lab *harness.Lab) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil,
		http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}}), http.StatusOK)
}

// lockAndDelete stores an object at key in compliance mode until date, reads its
// retention, deletes the version by its ID and looks for it.
func lockAndDelete(t *testing.T, lab *harness.Lab, key string, date time.Time) outcome {
	t.Helper()
	do := func(method, path string, headers http.Header) harness.S3Response {
		return harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, path, nil, headers)
	}
	stored := do(http.MethodPut, bucket+key, http.Header{
		"X-Amz-Object-Lock-Mode":              {"COMPLIANCE"},
		"X-Amz-Object-Lock-Retain-Until-Date": {date.Format(time.RFC3339)},
	})
	harness.S3Require(t, stored, http.StatusOK)
	version := url.QueryEscape(stored.Headers.Get("X-Amz-Version-Id"))
	if version == "" {
		t.Fatalf("%s has no version ID", key)
	}

	read := do(http.MethodGet, bucket+key+"?retention&versionId="+version, nil)
	harness.S3Require(t, read, http.StatusOK)
	var retention struct {
		Mode            string
		RetainUntilDate time.Time
	}
	if err := xml.Unmarshal(read.Body, &retention); err != nil || retention.Mode != "COMPLIANCE" {
		t.Fatalf("retention of %s: %+v, %v", key, retention, err)
	}

	deleted := do(http.MethodDelete, bucket+key+"?versionId="+version, nil)
	after := do(http.MethodGet, bucket+key+"?versionId="+version, nil)
	harness.S3Require(t, after, http.StatusOK, http.StatusNotFound)
	got := outcome{
		Date:   retention.RetainUntilDate,
		Delete: deleted.Code, Code: harness.S3ErrorCode(deleted.Body),
		Exists: after.Code == http.StatusOK,
	}
	t.Logf("%s locked until %s: %+v", key, date, got)
	return got
}
