package sync_status_ignores_bucket_option

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestSyncStatusOfBucket asks for the sync status of a bucket with the command that is for the
// whole zone.
func TestSyncStatusOfBucket(t *testing.T) {
	// Given a zone that replicates another one and has no bucket. Without --bucket the command
	// prints the state of the zone, and the command for buckets fails for a missing one.
	lab := harness.Start(t)
	requireZoneStatus(t, radosgwAdmin(lab, "sync", "status"))
	requireFailure(t, radosgwAdmin(lab, "bucket", "sync", "status", "--bucket", "tc-missing"))

	// When the command for the zone gets the name of a missing bucket.
	got := radosgwAdmin(lab, "sync", "status", "--bucket", "tc-missing")

	// Then it refuses the option and names the command for buckets. The defect is reproduced
	// if it prints the state of the zone.
	switch {
	case got.isZoneStatus():
		lab.Reproduced("the state of the zone is the answer for a missing bucket")
	case got.namesBucketCommand():
		lab.NotReproduced()
	default:
		t.Fatalf("the command neither printed the state of the zone nor refused the option: %+v", got)
	}
}
