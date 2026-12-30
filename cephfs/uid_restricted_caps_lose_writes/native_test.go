package uid_restricted_caps_lose_writes_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed writes.py
var writesProgram string

// TestUIDRestrictedWrites reports whether the data of a client with MDS capabilities for
// one user ID is lost.
func TestUIDRestrictedWrites(t *testing.T) {
	// Given a filesystem for a directory of the user 1000.
	lab := harness.Start(t)

	// When this user writes a file with a key for any user and one with a key for this
	// user ID, and another client reads them.
	o := harness.Decode[observation](t, lab.Python(writesProgram, lab.FS.FilesystemName))
	t.Logf("%+v", o)

	// Then the second file is empty on an affected version, and has its data on a fixed
	// one.
	lab.Report(judge(o))
}
