package subvolume_deauthorize_drops_mon_cap_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed deauthorize.py
var deauthorizeProgram string

// TestSubvolumeDeauthorize reports whether a key can no longer mount a subvolume after it
// was deauthorized for another one.
func TestSubvolumeDeauthorize(t *testing.T) {
	// Given a filesystem for two subvolumes.
	lab := harness.Start(t)

	// When a key that is authorized for both is deauthorized for one of them.
	o := harness.Decode[observation](t, lab.Python(deauthorizeProgram, lab.FS.FilesystemName))
	t.Logf("%+v", o)

	// Then the key has lost its capability for the monitors on an affected version, and
	// cannot mount the other subvolume. A fixed one has kept the capability.
	lab.Report(judge(o))
}
