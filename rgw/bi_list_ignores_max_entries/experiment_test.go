package bi_list_ignores_max_entries

import (
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestLimit lists a bucket index with fewer entries as the limit than the index has.
func TestLimit(t *testing.T) {
	// Given a bucket with 100 objects, all of which bi list prints without a limit.
	const objects, limit = 100, 10
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	putObjects(lab, objects)
	requireEntries(t, listIndex(lab), objects)

	// When the command gets the limit.
	entries := listIndex(lab, "--max-entries", fmt.Sprint(limit))

	// Then it prints as many entries as the limit. The defect is reproduced if it prints all.
	switch entries {
	case objects:
		lab.Reproduced("bi list prints all entries in spite of its limit")
	case limit:
		lab.NotReproduced()
	default:
		t.Fatalf("bi list prints %d entries with a limit of %d", entries, limit)
	}
}
