package full_sync_percent_key_stuck

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// page is the number of names on a page of a listing, and objects is more than that.
	page    = 1000
	objects = 1500
)

// TestFullSyncPercent replicates a bucket whose keys have a percent sign, so that the first
// page of its listing ends with such a key.
func TestFullSyncPercent(t *testing.T) {
	// Given two zones and two buckets that are not synchronized while 1500 objects are
	// stored in each. The keys of one bucket have a percent sign. Once the synchronization
	// of the other bucket is turned on, the second zone gets all its objects.
	lab := harness.Start(t)
	createBucketWithoutSync(lab, "tc-plain")
	storeObjects(lab, "tc-plain", "obj-", objects)
	requireNoneArrived(lab, "tc-plain")
	createBucketWithoutSync(lab, "tc-percent")
	storeObjects(lab, "tc-percent", "obj%-", objects)
	requireNoneArrived(lab, "tc-percent")
	enableSync(lab, "tc-plain")
	requireAllArrived(t, waitArrived(lab, "tc-plain", objects))

	// When the synchronization of the bucket with percent signs is turned on, which starts
	// with a full sync.
	enableSync(lab, "tc-percent")
	arrived := waitArrived(lab, "tc-percent", objects)

	// Then the second zone gets all objects too. The defect is reproduced if it only gets the
	// first page.
	switch arrived {
	case page:
		lab.Reproduced("the full sync stops after the first page of 1000 objects")
	case objects:
		lab.NotReproduced()
	default:
		t.Fatalf("%d of %d objects with a percent sign arrived, want %d or all", arrived, objects, page)
	}
}
