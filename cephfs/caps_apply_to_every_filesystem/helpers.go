package caps_apply_to_every_filesystem

import (
	_ "embed"
	"path"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
)

var (
	// makeSharedDirectoryProgram makes the directory as the administrator. The filesystems
	// are not mounted in the container, so this needs libcephfs.
	//
	//go:embed make_shared_directory.py
	makeSharedDirectoryProgram string
	// tryAccessProgram mounts a filesystem as the client and returns the error of each
	// operation.
	//
	//go:embed try_access_as_client.py
	tryAccessProgram string
)

// access is what a client could do on one filesystem: "ok" or the name of the error.
// Without a mount the others are empty.
type access struct{ Mount, Read, Create, Mkdir string }

// client is a container with the credentials of one identity and no others.
type client struct {
	identity  *ceph.ClientConfig
	container testcontainers.Container
}

// makeSharedDirectory makes a directory, which is named after the case, on each filesystem.
func makeSharedDirectory(lab *harness.Lab, filesystems ...string) string {
	lab.T.Helper()
	directory := "/" + path.Base(lab.T.Name())
	lab.Python(makeSharedDirectoryProgram, append([]string{directory}, filesystems...)...)
	return directory
}

// startClient starts a client with these caps, which is named after the case.
func startClient(lab *harness.Lab, mdsCaps, osdCaps string) client {
	lab.T.Helper()
	identity, err := lab.Cluster.CreateClient(lab.Ctx, path.Base(lab.T.Name()), ceph.ClientCaps{Mon: "allow r", MDS: mdsCaps, OSD: osdCaps})
	if err != nil {
		lab.T.Fatal(err)
	}
	stored, err := identity.Capabilities(lab.Ctx)
	if err != nil || stored.MDS != mdsCaps {
		lab.T.Fatalf("condition not established: the client has the MDS caps %q, want %q: %v", stored.MDS, mdsCaps, err)
	}
	container, err := testcontainers.Run(lab.Ctx, lab.Image, identity.WithIdentity(), ceph.WithIdleEntrypoint())
	testcontainers.CleanupContainer(lab.T, container)
	if err != nil {
		lab.T.Fatal(err)
	}
	return client{identity, container}
}

// tryAccess uses the directory on a new mount.
func tryAccess(lab *harness.Lab, c client, filesystem, directory string) access {
	lab.T.Helper()
	got := harness.Decode[access](lab.T, lab.ExecIn(c.container, "python3", "-c", tryAccessProgram,
		c.identity.User(), c.identity.KeyringPath(), filesystem, directory))
	lab.T.Logf("%s: %+v", filesystem, got)
	return got
}

func requireRead(t *testing.T, a access) {
	t.Helper()
	if a.Mount != "ok" || a.Read != "ok" {
		t.Fatalf("condition not established: the client cannot read: %+v", a)
	}
}

func requireWritesAllowed(t *testing.T, a access) {
	t.Helper()
	if want := (access{Mount: "ok", Read: "ok", Create: "ok", Mkdir: "ok"}); a != want {
		t.Fatalf("condition not established: the client cannot write to the other filesystem: %+v", a)
	}
}

func requireWritesRefused(t *testing.T, a access) {
	t.Helper()
	if a.Create != "EACCES" || a.Mkdir != "EACCES" {
		t.Fatalf("control not established: caps for one filesystem let the client write to it: %+v", a)
	}
}

func requireMountRefused(t *testing.T, a access) {
	t.Helper()
	if want := (access{Mount: "EPERM"}); a != want {
		t.Fatalf("control not established: the client has no caps for the other filesystem, but gets %+v", a)
	}
}
