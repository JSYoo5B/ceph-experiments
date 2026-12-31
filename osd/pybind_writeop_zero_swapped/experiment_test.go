package pybind_writeop_zero_swapped

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type zeroCase struct {
	offset, length int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestWriteOpZero zeroes a range of an object with WriteOp.zero of the Python binding.
func TestWriteOpZero(t *testing.T) {
	// The cases share the cluster: each has an object of its own.
	lab := harness.Start(t)
	lab.Exec("ceph", "osd", "pool", "create", pool, "8")
	for name, c := range map[string]zeroCase{
		"the offset and the length are equal": {
			offset: 8192, length: 8192,
			reproducesOnAffected: false,
		},
		"the offset and the length differ": {
			offset: 32768, length: 4096,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testZero(lab.In(t), c) })
	}
}

func testZero(lab *harness.Lab, c zeroCase) {
	// Given an object of 64 KiB without a zero.
	object := writeObject(lab, 65536)
	requireZeros(lab.T, readZeros(lab, object, 65536))

	// When a program calls WriteOp.zero(offset, length).
	zeroRange(lab, object, c.offset, c.length)

	// Then the object has zeros in this range only. The defect is reproduced if it has them
	// in the range with swapped numbers instead.
	got := readZeros(lab, object, 65536)
	want, swapped := zeros{Offset: c.offset, Length: c.length}, zeros{Offset: c.length, Length: c.offset}
	if !c.reproducesOnAffected {
		requireZeros(lab.T, got, want)
		return
	}
	switch {
	case slices.Equal(got, []zeros{swapped}):
		lab.Reproduced("WriteOp.zero swaps the offset and the length")
	case slices.Equal(got, []zeros{want}):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the object has zeros in %+v", got)
	}
}
