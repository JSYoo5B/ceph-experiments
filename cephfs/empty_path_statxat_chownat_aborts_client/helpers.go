package empty_path_statxat_chownat_aborts_client

import (
	_ "embed"
	"fmt"
	"syscall"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// newOwner is the user that ceph_chownat sets.
	newOwner = 1234
	// atEmptyPath is AT_EMPTY_PATH of Linux.
	atEmptyPath = 0x1000
)

var (
	//go:embed make_directory_with_file.py
	makeDirectoryProgram string
	// callProgram uses the C interface of libcephfs, because the Python binding has neither
	// of the calls.
	//
	//go:embed call_at_open_directory.py
	callProgram string
)

// call is one call of libcephfs in a process of its own.
type call struct {
	// Signal ended the process, or is 0 if the call returned Result.
	Signal syscall.Signal `json:"signal"`
	Result int            `json:"result"`
	// Owner is what ceph_statxat read or what the file or directory has after
	// ceph_chownat.
	Owner int `json:"owner"`
}

func (c call) aborted() bool { return c.Signal == syscall.SIGABRT }

// failed reports whether the call returned an error.
func (c call) failed() bool { return c.Signal == 0 && c.Result < 0 }

func (c call) succeeded(owner int) bool { return c == call{Owner: owner} }

func makeDirectoryWithFile(lab *harness.Lab, directory, file string) {
	lab.T.Helper()
	lab.Python(makeDirectoryProgram, lab.FS.FilesystemName, directory, file)
}

func callAt(lab *harness.Lab, operation, directory, path string, flags int) call {
	lab.T.Helper()
	got := harness.Decode[call](lab.T, lab.Python(callProgram, lab.FS.FilesystemName,
		operation, directory, path, fmt.Sprint(flags), fmt.Sprint(newOwner)))
	lab.T.Logf("ceph_%s with the path %q: %+v", operation, path, got)
	return got
}

func requireSuccess(t *testing.T, c call, owner int) {
	t.Helper()
	if !c.succeeded(owner) {
		t.Fatalf("control not established: %+v, want a success with the owner %d", c, owner)
	}
}
