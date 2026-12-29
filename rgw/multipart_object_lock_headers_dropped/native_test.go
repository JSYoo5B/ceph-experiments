package multipart_object_lock_headers_dropped_test

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "/tc-lock-multipart"

// legalHold is the header that locks an object until the hold is removed.
var legalHold = http.Header{"X-Amz-Object-Lock-Legal-Hold": {"ON"}}

// TestMultipartLegalHold reports whether a legal hold that is requested at the
// creation of a multipart upload is missing on the completed object.
func TestMultipartLegalHold(t *testing.T) {
	// Given a bucket with object lock and without a default retention. A hold
	// protects a version if it comes with a plain PUT or after the completion.
	lab := harness.Start(t)
	createLockedBucket(t, lab)
	plain := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"/plain", []byte("plain"), legalHold)
	harness.S3Require(t, plain, http.StatusOK)
	requireHeld(t, "a plain PUT", deleteVersion(t, lab, "/plain"))
	harness.S3Multipart(t, lab.Ctx, lab.S3, bucket+"/held-later", nil, []byte("part"))
	putLegalHold(t, lab, "/held-later")
	requireHeld(t, "a hold after the completion", deleteVersion(t, lab, "/held-later"))

	// When the hold is requested at the creation of the upload.
	harness.S3Multipart(t, lab.Ctx, lab.S3, bucket+"/multipart", legalHold, []byte("part"))
	got := deleteVersion(t, lab, "/multipart")

	// Then an affected version has dropped the hold and deletes the version, and
	// a fixed one has the hold and refuses.
	lab.Report(judge(got))
}

// createLockedBucket creates the bucket with object lock. The bucket goes with
// the cluster, because its locked versions cannot be deleted.
func createLockedBucket(t *testing.T, lab *harness.Lab) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil,
		http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}}), http.StatusOK)
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+"?object-lock", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var lock struct {
		ObjectLockEnabled string
		Rule              *struct{}
	}
	if err := xml.Unmarshal(r.Body, &lock); err != nil || lock.ObjectLockEnabled != "Enabled" || lock.Rule != nil {
		t.Fatalf("object lock of the bucket: %+v, %v", lock, err)
	}
}

func putLegalHold(t *testing.T, lab *harness.Lab, key string) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+key+"?legal-hold",
		[]byte("<LegalHold><Status>ON</Status></LegalHold>"), nil), http.StatusOK)
}

// deleteVersion reads the legal hold of the only version of key, deletes the
// version by its ID and looks for it.
func deleteVersion(t *testing.T, lab *harness.Lab, key string) outcome {
	t.Helper()
	do := func(method, query string) harness.S3Response {
		return harness.S3Do(t, lab.Ctx, lab.S3, "s3", method, bucket+key+query, nil, nil)
	}
	head := do(http.MethodHead, "")
	harness.S3Require(t, head, http.StatusOK)
	version := url.QueryEscape(head.Headers.Get("X-Amz-Version-Id"))
	if version == "" {
		t.Fatalf("%s has no version ID", key)
	}

	hold := do(http.MethodGet, "?legal-hold&versionId="+version)
	harness.S3Require(t, hold, http.StatusOK, http.StatusNotFound)
	var status struct{ Status string }
	if hold.Code == http.StatusOK {
		if err := xml.Unmarshal(hold.Body, &status); err != nil {
			t.Fatalf("legal hold of %s: %v", key, err)
		}
	}
	deleted := do(http.MethodDelete, "?versionId="+version)
	after := do(http.MethodHead, "?versionId="+version)
	harness.S3Require(t, after, http.StatusOK, http.StatusNotFound)
	got := outcome{
		Hold: status.Status, HoldCode: harness.S3ErrorCode(hold.Body),
		Delete: deleted.Code, DeleteCode: harness.S3ErrorCode(deleted.Body),
		Exists: after.Code == http.StatusOK,
	}
	t.Logf("%s: %+v", key, got)
	return got
}

func requireHeld(t *testing.T, how string, o outcome) {
	t.Helper()
	if !o.held() {
		t.Fatalf("control not established: %s: %+v", how, o)
	}
}
