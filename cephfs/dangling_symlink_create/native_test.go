package dangling_symlink_create_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// createRoot is the directory of the filesystem that holds the cases.
const createRoot = "/dangling-symlink-create"

// createProgram makes, acts on, observes or removes the cases. Each call mounts
// the filesystem with a libcephfs client of its own.
//
//go:embed create.py
var createProgram string

// TestCephFSCreateAtADanglingSymlink reports whether mkdir, symlink, hard
// link and mknod through libcephfs follow a symlink in the last component
// of the new name when its target does not exist.
func TestCephFSCreateAtADanglingSymlink(t *testing.T) {
	// Given a directory for each operation, with a relative and with an
	// absolute symlink target. It holds a dangling symlink and, as controls, a
	// regular file and a symlink to an existing file.
	lab := harness.Start(t)
	cases := createCases(createRoot)
	preparer := prepareCases(t, lab, cases)

	// When one mount runs each operation at the dangling symlink, at the
	// controls and at an unused name, and a later mount reads all names.
	acted := runCases[createAct](t, lab, "act", cases)
	observed := runCases[createSeen](t, lab, "observe", cases)
	if acted.Client == preparer || observed.Client == acted.Client {
		t.Fatalf("condition not established: the clients %d, %d and %d of the three steps are not three mounts", preparer, acted.Client, observed.Client)
	}

	// Then an affected client succeeds at the dangling symlink and makes the
	// entry at its target, and a fixed one reports EEXIST and makes nothing.
	lab.Report(judgeCreate(cases, acted.Cases, observed.Cases))
}

// caseReports is what one mount reports of every case.
type caseReports[T any] struct {
	Client uint64 `json:"client"`
	Cases  []T    `json:"cases"`
}

// prepareCases makes the directories of the cases and returns the client that
// did. They are removed before the cluster, also after a failure.
func prepareCases(t *testing.T, lab *harness.Lab, cases []createCase) uint64 {
	t.Helper()
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
		defer stop()
		var removed struct {
			Failed []string `json:"failed"`
		}
		if _, err := runCreate(ctx, lab, "remove", cases, &removed); err != nil || len(removed.Failed) > 0 {
			t.Errorf("remove the cases: %v, %v", err, removed.Failed)
		}
	})
	return runCases[struct{}](t, lab, "prepare", cases).Client
}

// runCases runs one mode of the program on a mount of its own.
func runCases[T any](t *testing.T, lab *harness.Lab, mode string, cases []createCase) caseReports[T] {
	t.Helper()
	var reports caseReports[T]
	raw, err := runCreate(lab.Ctx, lab, mode, cases, &reports)
	if err != nil {
		t.Fatalf("%s the cases: %v", mode, err)
	}
	t.Logf("%s: %s", mode, raw)
	return reports
}

func runCreate(ctx context.Context, lab *harness.Lab, mode string, cases []createCase, into any) (string, error) {
	spec, err := json.Marshal(cases)
	if err != nil {
		return "", err
	}
	return lab.RunPython(ctx, into, createProgram, mode, lab.FS.FilesystemName, createRoot, string(spec), createPayload)
}
