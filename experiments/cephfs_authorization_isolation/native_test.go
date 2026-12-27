package cephfs_authorization_isolation_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

// The two filesystems of the cluster.
const (
	CephFSIsolationFSA = "iso-a"
	CephFSIsolationFSB = "iso-b"
)

// fixture is one cluster with both filesystems and its administrative client.
type fixture struct {
	image   string
	cluster *ceph.Container
	admin   testcontainers.Container
	fsA     *cephfs.Filesystem
}

// TestCephFSAuthorizationIsolation evaluates three independent defects on one
// cluster. Each subtest reports its own result after its controls held.
func TestCephFSAuthorizationIsolation(t *testing.T) {
	image := experiment.Image(t)
	// The go test timeout of versions.json, 20 minutes, skips every cleanup.
	// End five minutes before it: the cleanup takes up to one minute for
	// failure diagnostics and two for the cluster, besides the clients.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	run := func(_ context.Context, image string, opts ...testcontainers.ContainerCustomizer) (*ceph.Container, error) {
		return ceph.Run(ctx, image, opts...)
	}
	f := fixture{image: image}
	f.cluster, f.admin = harness.NewSingleImageCluster(t, run, image, harness.FunctionalOSDConfig(t),
		cephfs.WithFilesystems(cephfs.Config{Name: CephFSIsolationFSA}, cephfs.Config{Name: CephFSIsolationFSB}))
	for _, fs := range cephfs.Filesystems(f.cluster) {
		if err := fs.WaitReady(ctx); err != nil {
			t.Fatal(err)
		}
		if fs.FilesystemName == CephFSIsolationFSA {
			f.fsA = fs
		}
	}
	if f.fsA == nil {
		t.Fatalf("the cluster has no filesystem %s", CephFSIsolationFSA)
	}

	for _, defect := range []struct {
		name string
		run  func(*testing.T, context.Context, fixture) ([]string, error)
	}{
		{"caps-per-filesystem", observeFilesystemCaps},
		{"snapshot-of-a-deleted-directory", observeDeletedDirectorySnapshot},
		{"same-named-subvolumes", observeSameNamedSubvolumes},
	} {
		t.Run(defect.name, func(t *testing.T) {
			symptoms, err := defect.run(t, ctx, f)
			if err != nil {
				t.Fatal(err)
			}
			experiment.Report(t, "cephfs_authorization_isolation/"+defect.name, image, symptoms)
		})
	}
}

// principal creates an identity with caps.
func (f fixture) principal(t *testing.T, ctx context.Context, name string, caps ceph.ClientCaps) *ceph.ClientConfig {
	t.Helper()
	identity, err := f.cluster.CreateClient(ctx, name, caps)
	if err != nil {
		t.Fatal(err)
	}
	return identity
}

// client starts a container that holds only the credentials of identity.
func (f fixture) client(t *testing.T, ctx context.Context, identity *ceph.ClientConfig) testcontainers.Container {
	t.Helper()
	client, err := testcontainers.Run(ctx, f.image, identity.WithIdentity(),
		ceph.WithIdleEntrypoint(),
		testcontainers.WithWaitStrategy(wait.ForExec([]string{"python3", "-c", "import cephfs, rados"})))
	if client != nil {
		testcontainers.CleanupContainer(t, client)
	}
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// probe runs a Python script in client and decodes the observation that it
// prints after "PROBE ".
func probe[T any](t *testing.T, ctx context.Context, client testcontainers.Container, script string, args ...string) T {
	t.Helper()
	out := harness.ExecOutput(t, ctx, client, append([]string{"python3", "-c", CephFSIsolationPreamble + script}, args...)...)
	for line := range strings.Lines(out) {
		if data, ok := strings.CutPrefix(line, "PROBE "); ok {
			var observed T
			if err := json.Unmarshal([]byte(data), &observed); err != nil {
				t.Fatal(err)
			}
			t.Logf("%+v", observed)
			return observed
		}
	}
	t.Fatalf("missing observation: %s", out)
	panic("unreachable")
}

// CephFSIsolationPreamble opens libcephfs handles for the administrator or for
// one principal, and names an errno the way the probes report it.
const CephFSIsolationPreamble = `import cephfs, errno, json, os, sys, threading
deadline = threading.Timer(90, lambda: os._exit(124))
deadline.daemon = True
deadline.start()
def handle(user=None, keyring=None):
    fs = cephfs.LibCephFS(conffile='/etc/ceph/ceph.conf', auth_id=user) if user else cephfs.LibCephFS(conffile='/etc/ceph/ceph.conf')
    if keyring:
        fs.conf_set('keyring', keyring)
    fs.conf_set('client_mount_timeout', '20')
    return fs
def code(error):
    return errno.errorcode.get(abs(error.args[0]), str(error.args[0]))
def attempt(operation):
    try:
        operation()
        return 'ok'
    except cephfs.Error as error:
        return code(error)
def read(fs, path):
    try:
        fd = fs.open(path.encode(), 'r')
    except cephfs.Error as error:
        return code(error)
    try:
        return fs.read(fd, 0, 64).decode()
    finally:
        fs.close(fd)
def write(fs, path, data):
    fd = fs.open(path.encode(), 'w', 0o644)
    fs.write(fd, data.encode(), 0)
    fs.fsync(fd, 0)
    fs.close(fd)
`
