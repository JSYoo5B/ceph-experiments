package fs_down_with_ephemeral_pins_aborts_mds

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
	//go:embed set_attribute.py
	setAttributeProgram string
	//go:embed count_intact_files.py
	countIntactFilesProgram string
)

// makeFiles makes directories below the directory, each with one file.
func makeFiles(lab *harness.Lab, directory string, count int) {
	lab.T.Helper()
	lab.Python(makeFilesProgram, lab.FS.FilesystemName, directory, fmt.Sprint(count))
}

func setAttribute(lab *harness.Lab, path, name, value string) {
	lab.T.Helper()
	lab.Python(setAttributeProgram, lab.FS.FilesystemName, path, name, value)
}

// requireFiles requires that each file of makeFiles has its data.
func requireFiles(lab *harness.Lab, directory string, count int) {
	lab.T.Helper()
	if intact := strings.TrimSpace(lab.Python(countIntactFilesProgram, lab.FS.FilesystemName, directory, fmt.Sprint(count))); intact != fmt.Sprint(count) {
		lab.T.Fatalf("%s of %d files have their data", intact, count)
	}
}
