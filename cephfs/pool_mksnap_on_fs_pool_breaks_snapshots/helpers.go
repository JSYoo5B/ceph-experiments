package pool_mksnap_on_fs_pool_breaks_snapshots

import (
	_ "embed"
	"fmt"
	"maps"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// notSupported is the exit status of ceph for EOPNOTSUPP.
const notSupported = 95

// The filesystem is not mounted in the container, so all access to it needs libcephfs.
var (
	//go:embed write_file.py
	writeFileProgram string
	//go:embed create_snapshot.py
	createSnapshotProgram string
	//go:embed read_file.py
	readFileProgram string
)

func writeFile(lab *harness.Lab, path, letter string, size int) {
	lab.T.Helper()
	lab.Python(writeFileProgram, lab.FS.FilesystemName, path, letter, fmt.Sprint(size))
}

func createSnapshot(lab *harness.Lab, directory, name string) {
	lab.T.Helper()
	lab.Python(createSnapshotProgram, lab.FS.FilesystemName, directory, name)
}

// letters counts each letter of a file.
type letters map[string]int

// only reports whether the file has this size and no other letter.
func (l letters) only(letter string, size int) bool {
	return maps.Equal(l, letters{letter: size})
}

func readFile(lab *harness.Lab, path string) letters {
	lab.T.Helper()
	got := harness.Decode[letters](lab.T, lab.Python(readFileProgram, lab.FS.FilesystemName, path))
	lab.T.Logf("%s: %v", path, got)
	return got
}

func requireLetters(t *testing.T, got letters, letter string, size int) {
	t.Helper()
	if !got.only(letter, size) {
		t.Fatalf("control not established: the snapshot has the letters %v, want only %d %s", got, size, letter)
	}
}

// dataPool returns the only data pool of the filesystem.
func dataPool(lab *harness.Lab) string {
	lab.T.Helper()
	for _, fs := range harness.Decode[[]struct {
		Name  string   `json:"name"`
		Pools []string `json:"data_pools"`
	}](lab.T, lab.Exec("ceph", "fs", "ls", "--format", "json")) {
		if fs.Name == lab.FS.FilesystemName && len(fs.Pools) == 1 {
			return fs.Pools[0]
		}
	}
	lab.T.Fatalf("filesystem %s has no single data pool", lab.FS.FilesystemName)
	return ""
}

// exitStatus runs a command that may fail.
func exitStatus(lab *harness.Lab, args ...string) int {
	lab.T.Helper()
	status, out, err := harness.ExecCombined(lab.Ctx, lab.Client, args...)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%q: exit status %d: %s", args, status, out)
	return status
}
