package fsync_hangs_under_write_delegation_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed delegation.py
var delegationProgram string

// TestFsyncUnderDelegation reports whether fsync does not return while the client
// holds a write delegation for the file.
func TestFsyncUnderDelegation(t *testing.T) {
	// Given a filesystem on which a client writes a file and fsync returns.
	lab := harness.Start(t)
	control := fsync(t, lab, "plain")

	// When a client does the same with a write delegation for the file.
	delegated := fsync(t, lab, "delegated")

	// Then an affected client waits for the delegation to end, and with a fixed
	// one fsync returns.
	lab.Report(judge(control, delegated))
}

func fsync(t *testing.T, lab *harness.Lab, file string) answer {
	t.Helper()
	a := harness.Decode[answer](t, lab.Python(delegationProgram, lab.FS.FilesystemName, file))
	t.Logf("fsync of the %s file: %+v", file, a)
	return a
}
