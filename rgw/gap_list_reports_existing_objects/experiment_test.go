package gap_list_reports_existing_objects

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestGapList looks for lost objects in a bucket with a key that begins with an underscore.
func TestGapList(t *testing.T) {
	// Given three objects that a client can read. A part of the data of "large" is in a tail
	// object.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	store(lab, "_underscore", 4)
	store(lab, "large", 8<<20)
	store(lab, "small", 4)

	// When rgw-gap-list runs, and once more after the tail object of "large" is lost.
	before := listGaps(lab, "_underscore", "large", "small")
	removeOnlyTail(lab)
	after := listGaps(lab, "_underscore", "large", "small")

	// Then it reports nothing at first and only "large" after the loss. The defect is
	// reproduced if it also reports the object with the underscore both times.
	switch {
	case slices.Equal(before, []string{"_underscore"}) && slices.Equal(after, []string{"_underscore", "large"}):
		lab.Reproduced("the tool reports an object with an underscore as lost")
	case len(before) == 0 && slices.Equal(after, []string{"large"}):
		lab.NotReproduced()
	default:
		t.Fatalf("the tool reports %q, and %q after the loss", before, after)
	}
}
