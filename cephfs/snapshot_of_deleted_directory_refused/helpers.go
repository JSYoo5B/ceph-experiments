package snapshot_of_deleted_directory_refused

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

const content = "dir1-child-bytes"

// The filesystem is not mounted in the containers, so all access to it needs libcephfs.
var (
	//go:embed make_directory.py
	makeDirectoryProgram string
	//go:embed make_file_and_snapshot.py
	makeFileAndSnapshotProgram string
	//go:embed remove_directory_as_client.py
	removeDirectoryProgram string
	//go:embed read_file_as_client.py
	readFileProgram string
)

// file is what a client gets from one file: the names of the errors, if any, and what it
// reads.
type file struct {
	MountError, OpenError, StatError string
	Content                          string
	Size                             int
}

var (
	intact       = file{Content: content, Size: len(content)}
	deleted      = file{OpenError: "ENOENT", StatError: "ENOENT"}
	refused      = file{OpenError: "EACCES", StatError: "EACCES"}
	mountRefused = file{MountError: "EPERM"}
)

// client is a container with the credentials of one identity and no others.
type client struct {
	identity  *ceph.ClientConfig
	container testcontainers.Container
}

func startClient(lab *harness.Lab, mdsCaps string) client {
	lab.T.Helper()
	identity, err := lab.Cluster.CreateClient(lab.Ctx, "restricted", ceph.ClientCaps{
		Mon: "allow r", MDS: mdsCaps, OSD: "allow rw tag cephfs data=" + lab.FS.FilesystemName,
	})
	if err != nil {
		lab.T.Fatal(err)
	}
	container, err := testcontainers.Run(lab.Ctx, lab.Image, identity.WithIdentity(), ceph.WithIdleEntrypoint())
	testcontainers.CleanupContainer(lab.T, container)
	if err != nil {
		lab.T.Fatal(err)
	}
	return client{identity, container}
}

func makeDirectory(lab *harness.Lab, directory string) {
	lab.T.Helper()
	lab.Python(makeDirectoryProgram, lab.FS.FilesystemName, directory)
}

// makeFileAndSnapshot makes the directory with a child, writes the file into the child and
// takes a snapshot of the directory.
func makeFileAndSnapshot(lab *harness.Lab, directory, child, name, snapshot string) {
	lab.T.Helper()
	lab.Python(makeFileAndSnapshotProgram, lab.FS.FilesystemName, directory, child, name, content, snapshot)
}

// removeDirectory deletes the file and then its directory, on a new mount of root.
func removeDirectory(lab *harness.Lab, c client, root, directory, name string) {
	lab.T.Helper()
	c.python(lab, removeDirectoryProgram, root, directory, name)
}

// readFile opens, reads and stats the file on a new mount of root.
func readFile(lab *harness.Lab, c client, root, path string) file {
	lab.T.Helper()
	got := harness.Decode[file](lab.T, c.python(lab, readFileProgram, root, path))
	lab.T.Logf("%s on a mount of %s: %+v", path, root, got)
	return got
}

func (c client) python(lab *harness.Lab, program string, args ...string) string {
	lab.T.Helper()
	return lab.ExecIn(c.container, append([]string{"python3", "-c", program, c.identity.User(), c.identity.KeyringPath(), lab.FS.FilesystemName}, args...)...)
}

func requireMountRefused(t *testing.T, f file) {
	t.Helper()
	if f != mountRefused {
		t.Fatalf("condition not established: the client is not restricted to its directory: %+v", f)
	}
}

func requireIntact(t *testing.T, f file) {
	t.Helper()
	if f != intact {
		t.Fatalf("condition not established: the client cannot read the file before the deletion: %+v", f)
	}
}

func requireDeleted(t *testing.T, f file) {
	t.Helper()
	if f != deleted {
		t.Fatalf("condition not established: the live file is not deleted: %+v", f)
	}
}
