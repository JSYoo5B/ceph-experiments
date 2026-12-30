package empty_path_statxat_chownat_aborts_client_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// callProgram makes the calls, each in a process of its own.
//
//go:embed calls.py
var callProgram string

// TestEmptyPath reports whether an empty path aborts a client of libcephfs.
func TestEmptyPath(t *testing.T) {
	// Given a directory with a file. A client can use ceph_statxat and
	// ceph_chownat with an open directory and the name of the file.
	lab := harness.Start(t)

	// When clients make the same calls with an empty path.
	calls := harness.Decode[[]call](t, lab.Python(callProgram, lab.FS.FilesystemName))
	for _, c := range calls {
		t.Logf("%+v", c)
	}

	// Then an affected client aborts, and a fixed one returns.
	lab.Report(judge(calls))
}
