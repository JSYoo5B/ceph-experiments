package olh_rollback_changes_mtime

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestFailedWrite uploads a new version of an object, and the upload fails halfway.
func TestFailedWrite(t *testing.T) {
	// Given an object from the time before the bucket had versioning. The object and the
	// index of the bucket have the same time.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	requireStatus(t, upload(lab, "object"), http.StatusOK)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	before := readTimes(lab, "object")
	requireSame(t, before)

	// When an upload of the same key fails after it has marked the object, at least three
	// seconds later. The option makes the gateway fail at this point with EIO (5).
	time.Sleep(time.Until(before.Object.Add(3 * time.Second)))
	lab.Exec("ceph", "config", "set", "client.admin", "rgw_debug_inject_set_olh_err", "5")
	waitUploadStatus(lab, "probe", http.StatusInternalServerError)
	requireStatus(t, upload(lab, "object"), http.StatusInternalServerError)
	lab.Exec("ceph", "config", "set", "client.admin", "rgw_debug_inject_set_olh_err", "0")
	waitUploadStatus(lab, "probe", http.StatusOK)
	after := readTimes(lab, "object")

	// Then both times are still the first ones. The defect is reproduced if the object has a
	// later time than before.
	switch {
	case after.Index.Equal(before.Index) && after.Object.After(before.Object):
		lab.Reproduced("a failed upload changes the modification time of the object")
	case after == before:
		lab.NotReproduced()
	default:
		t.Fatalf("not only the time of the object changed: %+v before and %+v after the failed upload", before, after)
	}
}
