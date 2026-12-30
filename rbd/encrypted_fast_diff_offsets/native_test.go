package encrypted_fast_diff_offsets_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed diff.py
var diffProgram string

// TestEncryptedFastDiff reports whether a fast diff of an encrypted image has wrong
// offsets.
func TestEncryptedFastDiff(t *testing.T) {
	// Given a pool for a plain and an encrypted image.
	lab := harness.Start(t)

	// When a program writes to the same offsets of both and asks which parts and
	// which objects have data.
	o := harness.Decode[observation](t, lab.Python(diffProgram, "tc-diff"))
	t.Logf("%+v", o)

	// Then an affected version reports the objects of the encrypted image at offsets
	// that are shifted by its header. A fixed one reports them like for the plain one.
	lab.Report(judge(o))
}
