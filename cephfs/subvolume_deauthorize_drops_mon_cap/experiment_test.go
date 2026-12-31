package subvolume_deauthorize_drops_mon_cap

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestSubvolumeDeauthorize mounts a subvolume with a key that has been deauthorized for
// another one.
func TestSubvolumeDeauthorize(t *testing.T) {
	// Given a key that is authorized for two subvolumes. A client with it has written a file
	// to the first one.
	lab := harness.Start(t)
	fs := lab.FS.FilesystemName
	s1, s2 := createSubvolume(lab, "s1"), createSubvolume(lab, "s2")
	lab.Exec("ceph", "fs", "subvolume", "authorize", fs, "s1", "tc-tenant")
	lab.Exec("ceph", "fs", "subvolume", "authorize", fs, "s2", "tc-tenant")
	before := readCapabilities(lab, "tc-tenant")
	requireMonitorCapability(t, before)
	requireMDSCapabilities(t, before, s1, s2)
	requireUsable(t, writeFile(lab, "tc-tenant", s1))

	// When the key is deauthorized for the second subvolume.
	lab.Exec("ceph", "fs", "subvolume", "deauthorize", fs, "s2", "tc-tenant")
	after := readCapabilities(lab, "tc-tenant")
	requireMDSCapabilities(t, after, s1)
	requireNoMDSCapability(t, after, s2)
	got := readFile(lab, "tc-tenant", s1)

	// Then a client with the key can still read the file. The defect is reproduced if it
	// cannot mount the first subvolume, because the key has no capability for the monitors
	// any more.
	switch {
	case after.Mon == "" && !got.Mounted:
		lab.Reproduced("a key cannot mount its other subvolumes after it was deauthorized for one")
	case after.Mon != "" && got == usable:
		lab.NotReproduced()
	default:
		t.Fatalf("the key neither lost its monitor capability and its mount nor kept both: %+v, %+v", after, got)
	}
}
