package bi_list_unicode_loop

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	objects = 1500
	// limit is far above the entries of one bucket, which has at most four for each object.
	limit = 10 * 4 * objects
)

// TestListNonASCII lists the index of a bucket and reshards it, which reads the index in the
// same way.
func TestListNonASCII(t *testing.T) {
	// Given two versioned buckets with one index shard and 1500 objects each. The names begin
	// with an ASCII letter in one, whose index can be listed and resharded, and with "é" in
	// the other.
	lab := harness.Start(t)
	createVersionedBucket(lab, "tc-ascii", 1)
	createVersionedBucket(lab, "tc-unicode", 1)
	upload(lab, "tc-ascii", "e", objects)
	upload(lab, "tc-unicode", "é", objects)
	ascii := listIndex(lab, "tc-ascii", limit)
	requireEachEntryOnce(t, ascii, 3*objects)
	requireSuccess(t, reshard(lab, "tc-ascii", 3))

	// When radosgw-admin does the same with the other bucket.
	unicode := listIndex(lab, "tc-unicode", limit)
	exitCode := reshard(lab, "tc-unicode", 3)

	// Then it finds as many entries as in the bucket with ASCII names. The defect is
	// reproduced if it reads the same entries again and again, so that neither command ends.
	switch {
	case !unicode.Ended && unicode.Entries >= limit && unicode.Distinct <= ascii.Distinct && exitCode == timedOut:
		lab.Reproduced("the listing of the bucket index repeats its entries without end, and the resharding does not end")
	case unicode == ascii && exitCode == 0:
		lab.NotReproduced()
	default:
		t.Fatalf("the bucket with non-ASCII names has another result: %+v, want %+v, and the resharding has the exit code %d", unicode, ascii, exitCode)
	}
}
