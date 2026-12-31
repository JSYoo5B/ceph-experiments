package same_named_subvolumes_share_namespace

import (
	_ "embed"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs/subvolume"
	"github.com/testcontainers/testcontainers-go"
)

// The subvolumes are not mounted in the containers, so access to their files needs libcephfs.
var (
	//go:embed write_file.py
	writeFileProgram string
	//go:embed read_file_as_client.py
	readFileProgram string
)

// refused is what readObject returns if the OSD refuses the read.
const refused = "EPERM"

// isolatedSubvolume is a subvolume with a RADOS namespace and one file.
type isolatedSubvolume struct {
	*subvolume.Subvolume
	pool, namespace string
	// object is the RADOS object with the content of the file.
	object, content string
}

// client is a container with the credentials of one identity and no others.
type client struct {
	identity  *ceph.ClientConfig
	container testcontainers.Container
}

func createIsolatedSubvolume(lab *harness.Lab, group, name string) isolatedSubvolume {
	lab.T.Helper()
	if _, err := subvolume.CreateGroup(lab.Ctx, lab.FS, subvolume.GroupConfig{Name: group}); err != nil {
		lab.T.Fatal(err)
	}
	volume, err := subvolume.Create(lab.Ctx, lab.FS, subvolume.Config{Name: name, GroupName: group, SizeBytes: 8 << 20, NamespaceIsolated: true})
	if err != nil {
		lab.T.Fatal(err)
	}
	info, err := subvolume.Info(lab.Ctx, lab.FS, name, group)
	if err != nil {
		lab.T.Fatal(err)
	}
	if info.PoolNamespace == "" {
		lab.T.Fatalf("condition not established: the subvolume of %s has no RADOS namespace", group)
	}
	content := "bytes-of-" + group
	object := lab.Python(writeFileProgram, lab.FS.FilesystemName, volume.Path+"/data", content)
	lab.T.Logf("%s/%s: object %s in the namespace %s of %s", group, name, object, info.PoolNamespace, info.DataPool)
	return isolatedSubvolume{volume, info.DataPool, info.PoolNamespace, object, content}
}

// startReader starts a client that Ceph has authorized to read the subvolume.
func startReader(lab *harness.Lab, s isolatedSubvolume) client {
	lab.T.Helper()
	reader, err := s.Authorize(lab.Ctx, subvolume.AuthorizationConfig{ClientID: "reader-" + s.GroupName, Access: "r"})
	if err != nil {
		lab.T.Fatal(err)
	}
	container, err := testcontainers.Run(lab.Ctx, lab.Image, reader.Client.WithIdentity(), ceph.WithIdleEntrypoint())
	testcontainers.CleanupContainer(lab.T, container)
	if err != nil {
		lab.T.Fatal(err)
	}
	return client{reader.Client, container}
}

// readObject reads the object of the subvolume from RADOS, without the MDS.
func readObject(lab *harness.Lab, c client, s isolatedSubvolume) string {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, c.container, "rados", "--name", c.identity.Name(), "--keyring", c.identity.KeyringPath(),
		"--pool", s.pool, "--namespace", s.namespace, "get", s.object, "-")
	got := string(out)
	switch {
	case err != nil:
		lab.T.Fatal(err)
	case code != 0 && strings.Contains(got, "(1) Operation not permitted"):
		got = refused
	case code != 0:
		lab.T.Fatalf("rados exited %d: %s", code, got)
	}
	lab.T.Logf("%s reads the object of %s: %q", c.identity.Name(), s.GroupName, got)
	return got
}

func requireSamePool(t *testing.T, a, b isolatedSubvolume) {
	t.Helper()
	if a.pool == "" || a.pool != b.pool {
		t.Fatalf("condition not established: the subvolumes are in the pools %q and %q", a.pool, b.pool)
	}
}

// requireReadsOwnFile requires that the client reads the file through CephFS and its object.
func requireReadsOwnFile(lab *harness.Lab, c client, s isolatedSubvolume) {
	lab.T.Helper()
	file := lab.ExecIn(c.container, "python3", "-c", readFileProgram, c.identity.User(), c.identity.KeyringPath(), lab.FS.FilesystemName, s.Path, "/data")
	if object := readObject(lab, c, s); file != s.content || object != s.content {
		lab.T.Fatalf("condition not established: the client reads %q from its own file and %q from its object, want %q", file, object, s.content)
	}
}
