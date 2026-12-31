package unordered_listing_skips_entries

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	objects = 800
	// The gateway reads 1100 entries at a time and skips the one after them. The names
	// decide the order of the entries, and with this number the skipped one is an object.
	// With 1200 it is an upload, which no listing shows.
	pendingUploads = 1300
)

type listingCase struct {
	bucket string
	// uploads is the number of multipart uploads that nobody finishes.
	uploads   int
	unordered bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestListing lists a bucket with 800 objects, with or without an order and unfinished
// uploads.
func TestListing(t *testing.T) {
	// The cases share the cluster: each has its own bucket, and none changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]listingCase{
		"unordered without uploads": {
			bucket: "tc-quiet", uploads: 0, unordered: true,
			reproducesOnAffected: false,
		},
		"ordered with many uploads": {
			bucket: "tc-busy-ordered", uploads: pendingUploads, unordered: false,
			reproducesOnAffected: false,
		},
		"unordered with many uploads": {
			bucket: "tc-busy-unordered", uploads: pendingUploads, unordered: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testListing(t, lab.In(t), c) })
	}
}

func testListing(t *testing.T, lab *harness.Lab, c listingCase) {
	// Given a bucket with the unfinished uploads and the objects.
	lab.OwnBuckets(c.bucket)
	startUploads(lab, c.bucket, c.uploads)
	stored := storeObjects(lab, c.bucket, objects)

	// When it is listed, page after page to the end.
	missing, extra := compare(list(lab, c.bucket, c.unordered), stored)

	// Then the listing has every object once. The defect is reproduced if it misses one: the
	// bucket has 2100 entries, so there is one part of 1100 with an entry after it.
	if !c.reproducesOnAffected {
		requireComplete(t, missing, extra)
		return
	}
	switch {
	case len(missing) == 1 && len(extra) == 0:
		lab.Reproduced("the unordered listing misses one object")
	case len(missing) == 0 && len(extra) == 0:
		lab.NotReproduced()
	default:
		t.Fatalf("the listing misses %d of %d objects, not only the one after the first part, or has keys in excess: %v", len(missing), objects, extra)
	}
}
