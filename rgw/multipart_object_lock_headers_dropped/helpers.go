package multipart_object_lock_headers_dropped

import (
	"encoding/xml"
	"net/http"
	"net/url"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// createLockedBucket creates a bucket with object lock. It goes with the
// cluster, because its locked versions cannot be deleted.
func createLockedBucket(lab *harness.Lab, bucket string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil,
		http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}}), http.StatusOK)
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+"?object-lock", nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var lock struct {
		ObjectLockEnabled string
		Rule              *struct{}
	}
	if err := xml.Unmarshal(r.Body, &lock); err != nil || lock.ObjectLockEnabled != "Enabled" || lock.Rule != nil {
		lab.T.Fatalf("condition not established: object lock of the bucket: %+v, %v", lock, err)
	}
}

func putLegalHold(lab *harness.Lab, path string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path+"?legal-hold",
		[]byte("<LegalHold><Status>ON</Status></LegalHold>"), nil), http.StatusOK)
}

// outcome is the legal hold that a version shows and what a DELETE of the
// version did.
type outcome struct {
	// Hold is the status of the hold, or empty with HoldCode if there is none.
	Hold, HoldCode string
	Delete         int
	DeleteCode     string
	Exists         bool
}

var (
	held               = outcome{Hold: "ON", Delete: http.StatusForbidden, DeleteCode: "AccessDenied", Exists: true}
	deletedWithoutHold = outcome{HoldCode: "ObjectLockConfigurationNotFoundError", Delete: http.StatusNoContent}
)

// deleteVersion reads the legal hold of the only version of an object, deletes the
// version by its ID and looks for it.
func deleteVersion(lab *harness.Lab, path string) outcome {
	lab.T.Helper()
	do := func(method, query string) harness.S3Response {
		return harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", method, path+query, nil, nil)
	}
	head := do(http.MethodHead, "")
	harness.S3Require(lab.T, head, http.StatusOK)
	version := url.QueryEscape(head.Headers.Get("X-Amz-Version-Id"))
	if version == "" {
		lab.T.Fatalf("%s has no version ID", path)
	}

	hold := do(http.MethodGet, "?legal-hold&versionId="+version)
	harness.S3Require(lab.T, hold, http.StatusOK, http.StatusNotFound)
	var status struct{ Status string }
	if hold.Code == http.StatusOK {
		if err := xml.Unmarshal(hold.Body, &status); err != nil {
			lab.T.Fatalf("legal hold of %s: %v", path, err)
		}
	}
	deleted := do(http.MethodDelete, "?versionId="+version)
	after := do(http.MethodHead, "?versionId="+version)
	harness.S3Require(lab.T, after, http.StatusOK, http.StatusNotFound)
	got := outcome{
		Hold: status.Status, HoldCode: harness.S3ErrorCode(hold.Body),
		Delete: deleted.Code, DeleteCode: harness.S3ErrorCode(deleted.Body),
		Exists: after.Code == http.StatusOK,
	}
	lab.T.Logf("%s: %+v", path, got)
	return got
}

func requireHeld(t *testing.T, got outcome) {
	t.Helper()
	if got != held {
		t.Fatalf("control not established: the version with a legal hold: %+v, want %+v", got, held)
	}
}
