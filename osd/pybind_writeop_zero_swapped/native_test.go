package pybind_writeop_zero_swapped_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "tc-zero"

//go:embed zero.py
var zeroProgram string

// TestWriteOpZero reports whether WriteOp.zero of the Python binding zeroes another
// range than the requested one.
func TestWriteOpZero(t *testing.T) {
	// Given a pool and the Python binding of the image under test.
	lab := harness.Start(t)
	lab.Exec("ceph", "osd", "pool", "create", pool, "8")

	// When a program zeroes 4 KiB at 32 KiB in one object and, as the control, 8 KiB
	// at 8 KiB in another one.
	objects := harness.Decode[[]object](t, lab.Python(zeroProgram, pool, "32768:4096", "8192:8192"))
	t.Logf("%+v", objects)

	// Then an affected binding swaps the two numbers, which only the first object
	// shows. A fixed one zeroes the requested range.
	lab.Report(judge(objects))
}
