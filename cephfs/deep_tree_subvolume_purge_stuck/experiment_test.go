package deep_tree_subvolume_purge_stuck

import (
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type removalCase struct {
	// depth is the number of directories that are nested in the subvolume.
	depth int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestRemoveSubvolume removes a subvolume with nested directories. Python limits the depth of
// a recursion to 1000.
func TestRemoveSubvolume(t *testing.T) {
	for name, c := range map[string]removalCase{
		"100 nested directories": {
			depth:                100,
			reproducesOnAffected: false,
		},
		"1200 nested directories": {
			depth:                1200,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRemoveSubvolume(t, c) })
	}
}

func testRemoveSubvolume(t *testing.T, c removalCase) {
	// Given a subvolume with nested directories and a file in the last one.
	lab := harness.Start(t)
	fs := lab.FS.FilesystemName
	lab.Exec("ceph", "fs", "subvolume", "create", fs, "subvolume")
	path := strings.TrimSpace(lab.Exec("ceph", "fs", "subvolume", "getpath", fs, "subvolume"))
	makeNestedDirectories(lab, path, c.depth)

	// When the subvolume is removed. The manager moves it to the trash and purges it later.
	lab.Exec("ceph", "fs", "subvolume", "rm", fs, "subvolume")
	purged := waitForEmptyTrash(lab, 4*time.Minute)
	recursionError := managerLogContains(lab, "RecursionError")

	// Then the trash becomes empty. The defect is reproduced if the subvolume stays there,
	// because each attempt of the manager ends with a RecursionError.
	if !c.reproducesOnAffected {
		requirePurged(t, purged, recursionError)
		return
	}
	switch {
	case !purged && recursionError:
		lab.Reproduced("the purge fails with a RecursionError and the removed subvolume stays in the trash")
	case purged && !recursionError:
		lab.NotReproduced()
	default:
		t.Fatalf("the purge neither failed with a RecursionError nor ended without one: purged %t, RecursionError %t", purged, recursionError)
	}
}
