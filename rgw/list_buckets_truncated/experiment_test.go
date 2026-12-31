package list_buckets_truncated

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestListBuckets lists the buckets of a user who has more of them than the gateway reads
// at once.
func TestListBuckets(t *testing.T) {
	// Given a gateway that reads five buckets at once (setup.yaml), and a user with 12. The
	// first four, which fit into one chunk, are all listed. radosgw-admin lists all 12.
	const chunk = 5
	lab := harness.Start(t)
	buckets := bucketNames(12)
	lab.OwnBuckets(buckets[:4]...)
	requireList(t, listBuckets(lab), buckets[:4])
	lab.OwnBuckets(buckets[4:]...)
	requireList(t, listBucketsAsAdmin(lab), buckets)

	// When the user lists the buckets.
	listed := listBuckets(lab)

	// Then the list has all of them. The defect is reproduced if it ends after the first
	// chunk.
	switch {
	case slices.Equal(listed, buckets):
		lab.NotReproduced()
	case slices.Equal(listed, buckets[:chunk]):
		lab.Reproduced("ListBuckets returned 5 of 12 buckets")
	default:
		t.Fatalf("the list has neither the first chunk nor all buckets: %v", listed)
	}
}
