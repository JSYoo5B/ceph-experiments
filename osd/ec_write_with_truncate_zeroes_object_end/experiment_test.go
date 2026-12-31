package ec_write_with_truncate_zeroes_object_end

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestWriteAndTruncate writes a part of the last stripe of an object and truncates the object
// within this stripe.
func TestWriteAndTruncate(t *testing.T) {
	// Given an erasure coded pool with stripes of 8 KiB and a replicated pool. As the
	// controls, the changes are right in two operations, and in one on the replicated pool.
	lab := harness.Start(t)
	createErasureCodedPool(lab)
	if got := writeAndTruncate(lab, erasureCoded, 2); !slices.Equal(got, intact) {
		t.Fatalf("control not established: two operations give %v, want %v", got, intact)
	}
	if got := writeAndTruncate(lab, replicated, 1); !slices.Equal(got, intact) {
		t.Fatalf("control not established: the replicated pool gives %v, want %v", got, intact)
	}

	// When one operation has both changes: a write to the first half of the last stripe and
	// the truncate to a size within the second half.
	got := writeAndTruncate(lab, erasureCoded, 1)

	// Then the bytes between the end of the write and the new size are the old ones. The
	// defect is reproduced if they are zeros.
	switch {
	case slices.Equal(got, zeroed):
		lab.Reproduced("the bytes after the write are zeros")
	case slices.Equal(got, intact):
		lab.NotReproduced()
	default:
		t.Fatalf("the object is %v, want %v", got, intact)
	}
}
