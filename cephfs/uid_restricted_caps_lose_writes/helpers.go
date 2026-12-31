package uid_restricted_caps_lose_writes

import (
	_ "embed"
	"fmt"
	"path"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The filesystem is not mounted in the container, so all access to it needs libcephfs. The
// defect also needs a client in user space.
var (
	//go:embed make_directory.py
	makeDirectoryProgram string
	//go:embed write_file_as_client.py
	writeFileProgram string
	//go:embed read_file.py
	readFileProgram string
)

// file has the size of a file and whether it has exactly the bytes that were written.
type file struct {
	Size  int  `json:"size"`
	Right bool `json:"right"`
}

// key is the name of a client and the file with its key, which stays in the container.
type key struct{ user, keyring string }

func makeDirectory(lab *harness.Lab, directory string, owner int) {
	lab.T.Helper()
	lab.Python(makeDirectoryProgram, lab.FS.FilesystemName, directory, fmt.Sprint(owner))
}

// createKey creates a key, which is named after the case, with these capabilities.
func createKey(lab *harness.Lab, caps ...string) key {
	lab.T.Helper()
	k := key{user: path.Base(lab.T.Name())}
	k.keyring = "/tmp/" + k.user + ".keyring"
	lab.Exec(append(append([]string{"ceph", "auth", "get-or-create", "client." + k.user}, caps...), "-o", k.keyring)...)
	return k
}

// writeFile writes a new file as a client of the user with this ID. An error or a short
// write fails the test.
func writeFile(lab *harness.Lab, k key, uid int, path string, size int) {
	lab.T.Helper()
	lab.Python(writeFileProgram, k.user, k.keyring, fmt.Sprint(uid), lab.FS.FilesystemName, path, fmt.Sprint(size))
}

// readFile reads a file, to which a client wrote this number of bytes, as the administrator.
func readFile(lab *harness.Lab, path string, written int) file {
	lab.T.Helper()
	got := harness.Decode[file](lab.T, lab.Python(readFileProgram, lab.FS.FilesystemName, path, fmt.Sprint(written)))
	lab.T.Logf("%s: %+v", path, got)
	return got
}

func requireComplete(t *testing.T, f file, size int) {
	t.Helper()
	if f != (file{Size: size, Right: true}) {
		t.Fatalf("control not established: the file of a key for any user: %+v", f)
	}
}
