package fsync_hangs_under_write_delegation

import (
	_ "embed"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// writeAndFsyncProgram is one client that may hold a delegation while it calls fsync.
//
//go:embed write_and_fsync.py
var writeAndFsyncProgram string

// answer is what fsync returned, if it did within 30 seconds.
type answer struct {
	Answered bool `json:"answered"`
	Result   int  `json:"result"`
}

var succeeded = answer{Answered: true}

func writeAndFsync(lab *harness.Lab, file string, delegation bool) answer {
	lab.T.Helper()
	got := harness.Decode[answer](lab.T, lab.Python(writeAndFsyncProgram, lab.FS.FilesystemName, file, strconv.FormatBool(delegation)))
	lab.T.Logf("fsync of the file %s: %+v", file, got)
	return got
}

func requireSuccess(t *testing.T, a answer) {
	t.Helper()
	if a != succeeded {
		t.Fatalf("control not established: fsync without a delegation: %+v", a)
	}
}
