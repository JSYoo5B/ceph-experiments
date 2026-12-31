package dot_keys_not_replicated

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestDotKeys replicates objects with the keys "." and ".." to another zone.
func TestDotKeys(t *testing.T) {
	// Given two zones that replicate, and a bucket.
	lab := harness.Start(t)
	first, second := lab.S3Client(lab.Zone("first").Gateway), lab.S3Client(lab.Zone("second").Gateway)
	createBucket(lab, first)
	waitForSync(lab, "second", "first")

	// When three objects are stored in the first zone, the one with an ordinary key as the
	// last. The client sends the paths as they are. The first zone has all of them.
	upload(lab, first, ".")
	upload(lab, first, "..")
	upload(lab, first, "ordinary")
	requireAll(t, read(lab, first))

	// Then all arrive in the second zone. The ordinary one shows that the zone has reached
	// them. The defect is reproduced if the others do not arrive in two more minutes.
	requireOrdinary(t, waitFor(lab, second, 5*time.Minute, objects.hasOrdinary))
	switch got := waitFor(lab, second, 2*time.Minute, objects.hasAll); got {
	case onlyOrdinary:
		lab.Reproduced(`the second zone does not get the objects "." and ".."`)
	case all:
		lab.NotReproduced()
	default:
		t.Fatalf("the second zone neither has all objects nor only the ordinary one: %+v", got)
	}
}
