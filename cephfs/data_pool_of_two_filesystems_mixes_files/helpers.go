package data_pool_of_two_filesystems_mixes_files

import (
	_ "embed"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The filesystems are not mounted in the container, so each step uses libcephfs.
var (
	//go:embed make_directory_in_pool.py
	makeDirectoryProgram string
	//go:embed create_files_with_equal_numbers.py
	createFilesProgram string
	//go:embed write_file.py
	writeFileProgram string
	//go:embed read_file.py
	readFileProgram string
)

// addDataPool tells whether the pool belongs to the filesystem now. It is false only if the
// monitors refuse the pool because another filesystem uses it.
func addDataPool(lab *harness.Lab, filesystem, pool string) bool {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "ceph", "fs", "add_data_pool", filesystem, pool)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("add %s to %s: exit code %d: %s", pool, filesystem, code, out)
	if code != 0 && !refusedAsUsed(string(out), pool) {
		lab.T.Fatalf("the monitors refuse %s for another reason: exit code %d: %s", pool, code, out)
	}
	return code == 0
}

// refusedAsUsed tells whether the message refuses the pool because a filesystem uses it.
func refusedAsUsed(message, pool string) bool {
	return strings.Contains(message, "RADOS pool '"+pool+"' is already used by filesystem '")
}

// setPool makes a directory whose files have their data in the pool.
func setPool(lab *harness.Lab, filesystem, directory, pool string) {
	lab.T.Helper()
	if got := lab.Python(makeDirectoryProgram, filesystem, directory, pool); got != pool {
		lab.T.Fatalf("condition not established: the files of %s go to the pool %q, want %q", directory, got, pool)
	}
}

// createFilesWithEqualNumbers creates empty files in the directory of the first filesystem
// and in the root of the second one until one of each have the same inode number, and
// returns their paths.
func createFilesWithEqualNumbers(lab *harness.Lab, first, directory, second string) (string, string) {
	lab.T.Helper()
	pair := harness.Decode[struct {
		First, Second string
		Inode         string
	}](lab.T, lab.Python(createFilesProgram, first, directory, second))
	lab.T.Logf("files with the same number: %+v", pair)
	return pair.First, pair.Second
}

func writeFile(lab *harness.Lab, filesystem, path, content string) {
	lab.T.Helper()
	lab.Python(writeFileProgram, filesystem, path, content)
}

// readFile reads with a new client, which has nothing in its cache.
func readFile(lab *harness.Lab, filesystem, path string) string {
	lab.T.Helper()
	content := lab.Python(readFileProgram, filesystem, path)
	lab.T.Logf("%s of %s: %q", path, filesystem, content)
	return content
}
