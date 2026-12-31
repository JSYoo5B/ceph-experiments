package dedup_estimate_refcount_overflow_abort

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestEstimateOfManyCopies lets a gateway count more copies of one object than fit into 16
// bits.
func TestEstimateOfManyCopies(t *testing.T) {
	// Given a gateway that can count 1000 objects with the same content, and a bucket with
	// 66000 of them.
	const few, many = 1000, 66000
	lab := harness.Start(t)
	createBucket(lab)
	uploadCopies(lab, 0, few)
	requireCounted(t, estimate(lab, few))
	uploadCopies(lab, few, many)

	// When the gateway counts all of them.
	got := estimate(lab, many)

	// Then the estimate ends. The defect is reproduced if the gateway aborts, because the
	// number of copies became zero.
	switch {
	case got.Running && got.Ended:
		lab.NotReproduced()
	case !got.Running && got.Crash == "val.count > 1":
		lab.Reproduced("the gateway aborts when it counts more than 65535 copies")
	default:
		t.Fatalf("the estimate neither ends nor aborts at the number of copies: %+v", got)
	}
}
