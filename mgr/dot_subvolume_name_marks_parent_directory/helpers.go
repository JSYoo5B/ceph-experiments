package dot_subvolume_name_marks_parent_directory

import (
	_ "embed"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The exit statuses of the ceph command: 0, ENOENT and EINVAL.
const success, noSuchEntry, invalid = 0, 2, 22

// printInodeProgram prints the inode number of a directory. The filesystem is not mounted in
// the container, so this needs libcephfs.
//
//go:embed print_inode_number.py
var printInodeProgram string

// subvolumeCommand runs "ceph fs subvolume" and returns its exit status.
func subvolumeCommand(lab *harness.Lab, args ...string) int {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, append([]string{"ceph", "fs", "subvolume"}, args...)...)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%q: exit status %d: %s", args, code, out)
	return code
}

// isSubvolume reports whether the MDS takes the directory for a subvolume.
func isSubvolume(lab *harness.Lab, path string) bool {
	lab.T.Helper()
	inode := strings.TrimSpace(lab.Python(printInodeProgram, "tc-fs", path))
	out := lab.Exec("sh", "-c", `exec "$0" "$@" 2>/dev/null`, "ceph", "tell", "mds.tc-fs:0", "dump", "inode", inode)
	dump := harness.Decode[struct {
		Path      string `json:"path"`
		Subvolume *bool  `json:"is_subvolume"`
	}](lab.T, out)
	if dump.Path != path || dump.Subvolume == nil {
		lab.T.Fatalf("the inode %s of %s: %+v", inode, path, dump)
	}
	lab.T.Logf("%s is a subvolume: %t", path, *dump.Subvolume)
	return *dump.Subvolume
}

func requireNoSubvolume(lab *harness.Lab, paths ...string) {
	lab.T.Helper()
	for _, path := range paths {
		if isSubvolume(lab, path) {
			lab.T.Fatalf("control not established: %s is a subvolume", path)
		}
	}
}

func requireStatus(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: the exit status is %d, want %d", got, want)
	}
}
