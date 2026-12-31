package ec_truncate_zero_then_up_abort

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type truncateCase struct {
	pool string
	// operations are sent one after another. Each has the sizes to which it truncates the
	// object, in their order.
	operations [][]int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestTruncateZeroThenUp truncates an object to 0 and then to a larger size.
func TestTruncateZeroThenUp(t *testing.T) {
	for name, c := range map[string]truncateCase{
		"two operations on the erasure coded pool": {
			pool: "erasure", operations: [][]int{{0}, {4096}},
			reproducesOnAffected: false,
		},
		"one operation on the replicated pool": {
			pool: "replicated", operations: [][]int{{0, 4096}},
			reproducesOnAffected: false,
		},
		"one operation on the erasure coded pool": {
			pool: "erasure", operations: [][]int{{0, 4096}},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testTruncate(t, c) })
	}
}

func testTruncate(t *testing.T, c truncateCase) {
	// Given a replicated pool, an erasure coded one with overwrites, and an object of 8 KiB
	// without a zero.
	lab := harness.Start(t)
	createErasureCodedPool(lab, "erasure")
	writeObject(lab, c.pool, "object", 8192)

	// When the object is truncated to 0 and to 4 KiB.
	answered := truncate(lab, c.pool, "object", c.operations)

	// Then it has 4 KiB of zeros. The defect is reproduced if an OSD aborts because the two
	// sizes differ, and the client gets no answer.
	osds := readOSDs(lab)
	if !c.reproducesOnAffected {
		requireDone(t, answered, osds)
		requireZeros(lab, c.pool, "object", 4096)
		return
	}
	switch {
	case !answered && abortedOnSizes(osds):
		lab.Reproduced("an OSD aborted on the sizes of the truncates and the operation got no answer")
	case answered && allRun(osds):
		requireZeros(lab, c.pool, "object", 4096)
		lab.NotReproduced()
	default:
		t.Fatalf("the operation has the answer %t, but the OSDs are: %+v", answered, osds)
	}
}
