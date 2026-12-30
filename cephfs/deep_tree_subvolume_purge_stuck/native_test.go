package deep_tree_subvolume_purge_stuck_test

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed tree.py
var treeProgram string

// TestDeepSubvolumePurge reports whether the data of a removed subvolume stays
// forever if its directories are nested deeply.
func TestDeepSubvolumePurge(t *testing.T) {
	// Given a filesystem whose removed subvolumes are purged, also with 100 nested
	// directories.
	lab := harness.Start(t)
	if r := removeSubvolume(t, lab, "shallow", 100); r != (result{Purged: true}) {
		t.Fatalf("control not established: a subvolume with 100 nested directories: %+v", r)
	}

	// When a subvolume with 1200 nested directories is removed.
	r := removeSubvolume(t, lab, "deep", 1200)

	// Then the manager of an affected version fails with every attempt, because
	// Python limits the depth of a recursion to 1000, and the data stays in the
	// trash. A fixed one purges it.
	lab.Report(judge(r))
}

// removeSubvolume creates a subvolume with nested directories, removes it and
// waits at most four minutes until the trash is empty.
func removeSubvolume(t *testing.T, lab *harness.Lab, name string, depth int) result {
	t.Helper()
	fs := lab.FS.FilesystemName
	lab.Exec("ceph", "fs", "subvolume", "create", fs, name)
	path := strings.TrimSpace(lab.Exec("ceph", "fs", "subvolume", "getpath", fs, name))
	lab.Python(treeProgram, fs, "make", path, fmt.Sprint(depth))
	lab.Exec("ceph", "fs", "subvolume", "rm", fs, name)
	var trash []string
	start := time.Now()
	for time.Since(start) < 4*time.Minute {
		if trash = harness.Decode[[]string](t, lab.Python(treeProgram, fs, "trash")); len(trash) == 0 {
			break
		}
		time.Sleep(5 * time.Second)
	}
	r := result{Purged: len(trash) == 0, RecursionError: recursionError(t, lab)}
	t.Logf("%s after %s: %+v, trash %v", name, time.Since(start).Round(time.Second), r, trash)
	return r
}

// recursionError reports whether the log of a manager has a RecursionError.
func recursionError(t *testing.T, lab *harness.Lab) bool {
	t.Helper()
	managers, err := lab.Cluster.Managers(lab.Ctx)
	if err != nil || len(managers) == 0 {
		t.Fatalf("%d managers, %v", len(managers), err)
	}
	found := false
	for _, manager := range managers {
		logs, err := manager.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		found = found || strings.Contains(string(log), "RecursionError")
	}
	return found
}
