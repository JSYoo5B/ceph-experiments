package deep_tree_subvolume_purge_stuck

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

// The filesystem is not mounted in the container, so all access to it needs libcephfs.
var (
	//go:embed make_nested_directories.py
	makeNestedDirectoriesProgram string
	//go:embed list_trash.py
	listTrashProgram string
)

func makeNestedDirectories(lab *harness.Lab, path string, depth int) {
	lab.T.Helper()
	lab.Python(makeNestedDirectoriesProgram, lab.FS.FilesystemName, path, fmt.Sprint(depth))
}

// waitForEmptyTrash reports whether the trash of the volumes module becomes empty in this
// time.
func waitForEmptyTrash(lab *harness.Lab, limit time.Duration) bool {
	lab.T.Helper()
	var trash []string
	start := time.Now()
	for time.Since(start) < limit {
		if trash = harness.Decode[[]string](lab.T, lab.Python(listTrashProgram, lab.FS.FilesystemName)); len(trash) == 0 {
			break
		}
		time.Sleep(5 * time.Second)
	}
	lab.T.Logf("the trash after %s: %v", time.Since(start).Round(time.Second), trash)
	return len(trash) == 0
}

// managerLogContains reports whether the log of a manager contains the text.
func managerLogContains(lab *harness.Lab, text string) bool {
	lab.T.Helper()
	managers, err := lab.Cluster.Managers(lab.Ctx)
	if err != nil || len(managers) == 0 {
		lab.T.Fatalf("%d managers, %v", len(managers), err)
	}
	found := false
	for _, manager := range managers {
		logs, err := manager.Logs(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			lab.T.Fatal(err)
		}
		found = found || strings.Contains(string(log), text)
	}
	lab.T.Logf("the log of a manager contains %q: %t", text, found)
	return found
}

func requirePurged(t *testing.T, purged, recursionError bool) {
	t.Helper()
	if !purged || recursionError {
		t.Fatalf("control not established: purged %t, RecursionError %t", purged, recursionError)
	}
}
