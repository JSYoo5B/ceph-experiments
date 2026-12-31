package autotrim_removes_archived_bucket

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAutotrim trims the bucket index logs by hand in an archive zone, which keeps the buckets
// that the other zones delete.
func TestAutotrim(t *testing.T) {
	// Given an archive zone that has kept a bucket after its deletion in the normal zone. If
	// the version marks the instance of a deleted bucket, both zones have the mark: only a
	// marked instance can be trimmed. The archive zone must have the instance before the
	// deletion, because it does not mark one that arrives later.
	lab := harness.Start(t)
	makeArchiveZone(lab)
	createBucket(lab, "normal", "object-0", "object-1", "object-2")
	waitForBucket(lab)
	deleteBucket(lab, "normal", "object-0", "object-1", "object-2")
	marks := len(readZone(lab, "normal").Marked) > 0
	kept := waitForKeptBucket(lab, marks)

	// The trim works in the normal zone and does not change the archive zone.
	requireSuccess(t, autotrim(lab, "normal"))
	requireSame(t, readZone(lab, "archive"), kept)

	// When an operator runs the trim in the archive zone, up to five times.
	var trim result
	var left zone
	for range 5 {
		trim = autotrim(lab, "archive")
		left = readZone(lab, "archive")
		if trim.Exit != 0 || len(left.Instances) != len(kept.Instances) {
			break
		}
	}

	// Then all instances of the bucket are left. The defect is reproduced if the trim has
	// removed one. A corrected version may refuse to trim in an archive zone.
	switch {
	case trim.Exit == 0 && len(left.Instances) < len(kept.Instances):
		lab.Reproduced("the trim removes an instance of a bucket that the archive zone keeps")
	case (trim.Exit == 0 || trim.refusedInZone()) && len(left.Instances) == len(kept.Instances):
		lab.NotReproduced()
	default:
		t.Fatalf("the trim neither removed an instance nor left all of them: %+v, instances %+v, before %+v", trim, left, kept)
	}
}
