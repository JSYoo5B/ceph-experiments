package encrypted_clone_flatten_test

import (
	"bytes"
	_ "embed"
	"fmt"
	"runtime"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rbd"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

const (
	clonePool      = "clone-test"
	cloneNamespace = "consumer"
	cloneImage     = clonePool + "/" + cloneNamespace + "/encrypted-child"
	restoredImage  = clonePool + "/" + cloneNamespace + "/encrypted-restored"
)

var (
	// cloneProgram runs one phase of the experiment with librbd.
	//
	//go:embed clone.py
	cloneProgram string
	// sentinelProgram puts an image into the trash of each other namespace and
	// later requires that it is unchanged.
	//
	//go:embed sentinel.py
	sentinelProgram string
)

// TestRBDEncryptedCloneFlatten observes which passphrase opens a LUKS2 clone
// with a passphrase of its own once it is flattened and once it is restored
// from a backup.
func TestRBDEncryptedCloneFlatten(t *testing.T) {
	// Given a LUKS2 clone that was formatted with its own passphrase and opens
	// only together with the passphrase of its LUKS2 parent.
	lab := harness.Start(t)
	c := newCloneCase(t, lab)
	c.sentinels("seed")
	ids := c.prepare(t)

	// When the clone is flattened and its parent removed, and when it is then
	// backed up and restored under a new name.
	c.phase(t, "flatten", ids.parent, ids.child)
	c.restoreBackup(t)
	c.phase(t, "restore")

	// Then its own passphrase opens both images with the expected bytes and the
	// passphrase of the parent opens neither, as the phases required.
	c.sentinels("verify-and-remove")
	c.requireSamePool(t)
	lab.Observe("key that opens a flattened clone", "its own only")
	lab.Observe("key that opens a restored clone", "its own only")
}

// cloneCase is the pool with a client that may only use the consumer
// namespace.
type cloneCase struct {
	lab      *harness.Lab
	pool     *ceph.Pool
	poolID   int64
	fsid     string
	identity *ceph.ClientConfig
	client   testcontainers.Container
}

// newCloneCase initializes the pool with its namespaces and starts the client.
func newCloneCase(t *testing.T, lab *harness.Lab) *cloneCase {
	t.Helper()
	t.Logf("host %s/%s", runtime.GOOS, runtime.GOARCH)
	c := &cloneCase{lab: lab}
	var err error
	if c.pool, err = lab.Cluster.Pool(lab.Ctx, clonePool); err != nil {
		t.Fatal(err)
	}
	if err := rbd.InitPool(lab.Ctx, lab.Cluster, clonePool); err != nil {
		t.Fatal(err)
	}
	for _, namespace := range []string{cloneNamespace, "foreign"} {
		if _, err := rbd.CreateNamespace(lab.Ctx, lab.Cluster, clonePool, namespace); err != nil {
			t.Fatal(err)
		}
	}
	lab.WaitClean(lab.Site)
	observer, err := ceph.Observe(lab.Cluster)
	if err != nil {
		t.Fatal(err)
	}
	status, err := observer.Status(lab.Ctx)
	if err != nil || status.FSID == "" {
		t.Fatalf("cluster identity: %v, error %v", status.FSID, err)
	}
	c.fsid = status.FSID
	state, err := c.pool.Status(lab.Ctx)
	if err != nil || state.ID <= 0 || state.Type != "replicated" || state.Size != 1 || state.MinSize != 1 {
		t.Fatalf("pool: %+v, error %v", state, err)
	}
	c.poolID = state.ID
	c.startClient(t)
	return c
}

func (c *cloneCase) startClient(t *testing.T) {
	t.Helper()
	const profile = "profile rbd pool=" + clonePool + " namespace=" + cloneNamespace
	var err error
	if c.identity, err = c.lab.Cluster.CreateClient(c.lab.Ctx, "clone-test", ceph.ClientCaps{Mon: "profile rbd", MGR: profile, OSD: profile}); err != nil {
		t.Fatal(err)
	}
	c.client, err = testcontainers.Run(c.lab.Ctx, c.lab.Image, c.identity.WithIdentity(), ceph.WithIdleEntrypoint(),
		testcontainers.WithWaitStrategy(wait.ForExec([]string{"python3", "-c", "import rados, rbd"})))
	if c.client != nil {
		testcontainers.CleanupContainer(t, c.client)
	}
	if err != nil {
		t.Fatal(err)
	}
}

// prepare makes the encrypted parent and its clone and returns their IDs.
func (c *cloneCase) prepare(t *testing.T) cloneIDs {
	t.Helper()
	ids, err := preparedIDs(c.runPhase(t, "prepare"), c.fsid, c.poolID)
	if err != nil {
		t.Fatal(err)
	}
	return ids
}

// phase runs a phase of cloneProgram and requires its proof.
func (c *cloneCase) phase(t *testing.T, name string, ids ...string) {
	t.Helper()
	if output := c.runPhase(t, name, ids...); !validProof(output, name, c.fsid, c.poolID) {
		t.Fatalf("missing %s proof: %s", name, output)
	}
}

// runPhase runs a phase of cloneProgram in the restricted client.
func (c *cloneCase) runPhase(t *testing.T, name string, ids ...string) string {
	t.Helper()
	t.Logf("checking %s", name)
	return c.lab.ExecIn(c.client, append([]string{"python3", "-c", cloneProgram, name, clonePool, cloneNamespace,
		c.identity.Name(), c.identity.KeyringPath(), c.fsid, fmt.Sprint(c.poolID)}, ids...)...)
}

// sentinels seeds or verifies the images in the other namespaces.
func (c *cloneCase) sentinels(phase string) {
	c.lab.T.Helper()
	c.lab.Python(sentinelProgram, clonePool, phase)
}

// restoreBackup exports the flattened clone and restores it as another image.
func (c *cloneCase) restoreBackup(t *testing.T) {
	t.Helper()
	var archive bytes.Buffer
	if err := rbd.ExportBackup(c.lab.Ctx, c.lab.Client, cloneImage, &archive); err != nil {
		t.Fatal(err)
	}
	if err := rbd.RestoreBackup(c.lab.Ctx, c.lab.Client, restoredImage, &archive); err != nil {
		t.Fatal(err)
	}
}

func (c *cloneCase) requireSamePool(t *testing.T) {
	t.Helper()
	if after, err := c.pool.Status(c.lab.Ctx); err != nil || after.ID != c.poolID {
		t.Fatalf("pool changed: before=%d after=%+v error=%v", c.poolID, after, err)
	}
}
