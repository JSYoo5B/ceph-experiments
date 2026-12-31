package copy_delete_grows_refcount_attribute

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRetiredReferences copies an object many times and deletes each copy. The copies share
// its tail object, which has the references to them in an attribute.
func TestRetiredReferences(t *testing.T) {
	// Given a small object without a tail object, whose attribute a copy does not create,
	// and an object of 8 MiB with one tail object, whose attribute the first copy creates.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	upload(lab, "small", 4)
	head := onlyObject(lab, "")
	upload(lab, "large", 8<<20)
	tail := onlyObject(lab, "__shadow_")
	requireNoReferences(t, attributeSize(lab, tail))
	copyAndDelete(lab, "small", 1)
	requireNoReferences(t, attributeSize(lab, head))
	copyAndDelete(lab, "large", 1)
	first := attributeSize(lab, tail)
	requireReferences(t, first)

	// When the large object is copied 500 times more, and each copy is deleted.
	const copies = 500
	copyAndDelete(lab, "large", copies)
	last := attributeSize(lab, tail)
	requireReferences(t, last)

	// Then the attribute has kept its size. The defect is reproduced if it still has a
	// reference for each deleted copy. A reference is the tag of a request, which has more
	// than 16 bytes.
	t.Logf("%d bytes of references after one copy, %d after %d more", first, last, copies)
	switch growth := last - first; {
	case growth >= 16*copies:
		lab.Reproduced("the references of deleted copies stay in the attribute of the tail object")
	case growth > -64 && growth < 64:
		lab.NotReproduced()
	default:
		t.Fatalf("the attribute has grown by %d bytes with %d copies", growth, copies)
	}
}
