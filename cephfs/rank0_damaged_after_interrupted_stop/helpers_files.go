package rank0_damaged_after_interrupted_stop

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The filesystem is not mounted in the container, so all access to it needs libcephfs.
var (
	//go:embed write_files.py
	writeFilesProgram string
	//go:embed read_files.py
	readFilesProgram string
)

// files has the content of each file by its path.
var files = map[string]string{
	"/file0": strings.Repeat("data 0", 1000),
	"/file1": strings.Repeat("data 1", 1000),
	"/file2": strings.Repeat("data 2", 1000),
}

func writeFiles(lab *harness.Lab) {
	lab.T.Helper()
	contents, err := json.Marshal(files)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.Python(writeFilesProgram, lab.FS.FilesystemName, string(contents))
}

// requireFiles reads the files with a new client.
func requireFiles(lab *harness.Lab) {
	lab.T.Helper()
	paths := slices.Sorted(maps.Keys(files))
	got := harness.Decode[map[string]string](lab.T, lab.Python(readFilesProgram, append([]string{lab.FS.FilesystemName}, paths...)...))
	if !maps.Equal(got, files) {
		lab.T.Fatalf("condition not established: the files have other contents after down and up: %.200v", got)
	}
}
