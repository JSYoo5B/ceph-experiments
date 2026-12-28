package authorization_isolation_test

import (
	_ "embed"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// The two filesystems of setup.json. The first one is the Lab's FS.
const (
	filesystemA = "iso-a"
	filesystemB = "iso-b"
)

// TestCephFSAuthorizationIsolation evaluates three independent defects on one
// cluster. Each subtest reports its own result after its controls held.
func TestCephFSAuthorizationIsolation(t *testing.T) {
	cluster := harness.Start(t)

	t.Run("caps-per-filesystem", func(t *testing.T) {
		// Given a world-writable directory on both filesystems and a client
		// whose OSD caps allow writes to both, so that only its MDS caps can
		// refuse one.
		lab := cluster.In(t)
		seedSharedDirectory(lab, filesystemA, filesystemB)
		multi := newPrincipal(lab, "iso-multi", capsOnBoth(capsVariants()[0]))

		// When its MDS caps make each filesystem the read-only one in turn, in
		// either clause order, and it writes to both. The control is a client
		// with a clause for one filesystem alone.
		observed := accessWithEach(lab, multi, capsVariants())
		single := newPrincipal(lab, "iso-only-a", capsOnA())
		own, foreign := single.access(lab, filesystemA, "only"), single.access(lab, filesystemB, "only")

		// Then an affected MDS lets it write to the read-only filesystem, and
		// a fixed one refuses that with EACCES.
		lab.Defect("caps-per-filesystem").Report(judgeCaps(observed, own, foreign))
	})

	t.Run("snapshot-of-a-deleted-directory", func(t *testing.T) {
		// Given a client restricted to /dir1 and a snapshot of /dir1 that holds
		// /dir1/child/file.
		lab := cluster.In(t)
		restricted := newPrincipal(lab, "iso-dir1", capsOnDir1(filesystemB))
		snapshotDir1(lab, filesystemB)
		before := restricted.readSnapshot(lab, filesystemB, "before")

		// When the client deletes the live /dir1/child and reads the file in
		// the snapshot again.
		after := restricted.readSnapshot(lab, filesystemB, "delete")

		// Then an affected MDS refuses the read with EACCES, and a fixed one
		// returns the same bytes as before.
		lab.Defect("snapshot-of-a-deleted-directory").Report(judgeSnapshot(before, after))
	})

	t.Run("same-named-subvolumes", func(t *testing.T) {
		// Given two namespace-isolated subvolumes with one name in two groups,
		// each with a file and a reader of its own.
		lab := cluster.In(t)
		tenants := []*tenant{newTenant(lab, "tenant-a", "shared-name"), newTenant(lab, "tenant-b", "shared-name")}

		// When each reader reads its own data and then the RADOS object of the
		// other subvolume.
		observed := readAcross(lab, tenants)

		// Then an affected version keeps both in one RADOS namespace, where
		// each reader gets the other's bytes. A fixed one keeps two namespaces
		// and refuses the read with EPERM.
		lab.Defect("same-named-subvolumes").Report(judgeSubvolumes(observed))
	})
}

// principal is an identity and a container that holds only its credentials.
type principal struct {
	identity *ceph.ClientConfig
	client   testcontainers.Container
}

func newPrincipal(lab *harness.Lab, name string, caps ceph.ClientCaps) principal {
	lab.T.Helper()
	identity, err := lab.Cluster.CreateClient(lab.Ctx, name, caps)
	if err != nil {
		lab.T.Fatal(err)
	}
	return principal{identity, startClient(lab, identity)}
}

// startClient starts a container that holds only the credentials of identity.
func startClient(lab *harness.Lab, identity *ceph.ClientConfig) testcontainers.Container {
	lab.T.Helper()
	client, err := testcontainers.Run(lab.Ctx, lab.Image, identity.WithIdentity(),
		ceph.WithIdleEntrypoint(),
		testcontainers.WithWaitStrategy(wait.ForExec([]string{"python3", "-c", "import cephfs, rados"})))
	if client != nil {
		testcontainers.CleanupContainer(lab.T, client)
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	return client
}

// preamble is what every other program of this directory begins with.
//
//go:embed preamble.py
var preamble string

// probe runs a program in client and decodes the observation that it prints
// after "PROBE ".
func probe[T any](lab *harness.Lab, client testcontainers.Container, program string, args ...string) T {
	lab.T.Helper()
	out := lab.ExecIn(client, append([]string{"python3", "-c", preamble + program}, args...)...)
	for line := range strings.Lines(out) {
		if data, ok := strings.CutPrefix(line, "PROBE "); ok {
			observed := harness.Decode[T](lab.T, data)
			lab.T.Logf("%+v", observed)
			return observed
		}
	}
	lab.T.Fatalf("missing observation: %s", out)
	panic("unreachable")
}

// args returns the arguments of a program that runs as the principal: its name,
// its keyring and the rest.
func (p principal) args(rest ...string) []string {
	return append([]string{p.identity.User(), p.identity.KeyringPath()}, rest...)
}
