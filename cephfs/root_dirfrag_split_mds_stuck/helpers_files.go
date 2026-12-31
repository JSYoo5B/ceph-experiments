package root_dirfrag_split_mds_stuck

import (
	_ "embed"
	"fmt"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The filesystem is not mounted in the container, so all access to it needs libcephfs.
var (
	//go:embed make_files.py
	makeFilesProgram string
	//go:embed count_intact_files.py
	countIntactFilesProgram string
)

// makeFiles makes count files in each of the directories, and the directories below the
// root.
func makeFiles(lab *harness.Lab, count int, directories ...string) {
	lab.T.Helper()
	lab.Python(makeFilesProgram, append([]string{lab.FS.FilesystemName, fmt.Sprint(count)}, directories...)...)
}

// requireFiles requires that every file of makeFiles has its data.
func requireFiles(lab *harness.Lab, count int, directories ...string) {
	lab.T.Helper()
	intact := strings.TrimSpace(lab.Python(countIntactFilesProgram, append([]string{lab.FS.FilesystemName, fmt.Sprint(count)}, directories...)...))
	if want := fmt.Sprint(count * len(directories)); intact != want {
		lab.T.Fatalf("%s of %s files have their data", intact, want)
	}
}
