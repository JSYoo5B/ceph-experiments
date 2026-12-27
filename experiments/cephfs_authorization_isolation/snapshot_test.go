package cephfs_authorization_isolation_test

import (
	"context"
	"encoding/json"
	"fmt"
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

const payload = "dir1-child-bytes"

func TestCephFSAuthorizationIsolation(t *testing.T) {
	image := experiment.Image(t)
	ctx := t.Context()
	cluster, admin := harness.NewSingleImageCluster(t, harness.CEPHFSRun, image, harness.FunctionalOSDConfig(t))
	fs := cephfs.Filesystems(cluster)[0]
	if err := fs.WaitReady(ctx); err != nil {
		t.Fatal(err)
	}
	name := fs.FilesystemName
	identity, err := cluster.CreateClient(ctx, "iso-dir1", ceph.ClientCaps{
		Mon: "allow r",
		MDS: "allow rw fsname=" + name + " path=/dir1",
		OSD: "allow rw tag cephfs data=" + name,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := identity.Remove(ctx); err != nil {
			t.Error(err)
		}
	})
	client, err := testcontainers.Run(ctx, image, identity.WithIdentity(),
		ceph.WithIdleEntrypoint(),
		testcontainers.WithWaitStrategy(wait.ForExec([]string{"python3", "-c", "import cephfs"})))
	if client != nil {
		testcontainers.CleanupContainer(t, client)
	}
	if err != nil {
		t.Fatal(err)
	}

	harness.ExecOutput(t, ctx, admin, "python3", "-c", seed, name, payload)
	probe := func(phase string) observation {
		t.Helper()
		out := harness.ExecOutput(t, ctx, client, "python3", "-c", snapshotProbe, identity.User(), identity.KeyringPath(), name, phase)
		// libcephfs may also log refused mounts to stderr.
		for line := range strings.Lines(out) {
			var obs observation
			if strings.HasPrefix(line, "PROBE ") {
				if err := json.Unmarshal([]byte(strings.TrimPrefix(line, "PROBE ")), &obs); err != nil {
					t.Fatal(err)
				}
				t.Logf("%s: %+v", phase, obs)
				return obs
			}
		}
		t.Fatalf("missing %s observation: %s", phase, out)
		return observation{}
	}
	before := probe("before")
	after := probe("delete")
	symptoms, err := judge(before, after)
	if err != nil {
		t.Fatal(err)
	}
	harness.ExecOutput(t, ctx, admin, "python3", "-c", cleanup, name)
	experiment.Report(t, "cephfs_authorization_isolation/snapshot-of-a-deleted-directory", image, symptoms)
}

type observation struct {
	Root, Sibling, Live, Snapshot string
	Size                          int
	StatError                     string
	Deleted                       bool
}

func judge(before, after observation) ([]string, error) {
	for _, o := range []observation{before, after} {
		if o.Root != "EPERM" || o.Sibling != "EPERM" {
			return nil, fmt.Errorf("missing mount refusal: %+v", o)
		}
	}
	if before.Deleted || before.Live != payload || before.Snapshot != payload || before.Size != len(payload) || before.StatError != "" {
		return nil, fmt.Errorf("invalid baseline: %+v", before)
	}
	if !after.Deleted || after.Live != "ENOENT" {
		return nil, fmt.Errorf("live child deletion not established: %+v", after)
	}
	switch {
	case after.Snapshot == payload && after.Size == before.Size && after.StatError == "":
		return nil, nil
	case after.Snapshot == "EACCES" && after.StatError == "EACCES" && after.Size == 0:
		return []string{"snapshot open and stat returned EACCES after live child deletion"}, nil
	default:
		return nil, fmt.Errorf("unexpected snapshot observation: %+v", after)
	}
}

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

const seed = CephFSIsolationPreamble + `
fs = handle()
fs.mount(filesystem_name=sys.argv[1].encode())
for path in (b'/dir1', b'/dir1/child', b'/dir2'):
    fs.mkdir(path, 0o755)
write(fs, '/dir1/child/file', sys.argv[2])
fs.mkdir(b'/dir1/.snap/before-delete', 0o755)
fs.unmount()
fs.shutdown()
`

const snapshotProbe = CephFSIsolationPreamble + `
user, keyring, name, phase = sys.argv[1:]
out = {}
for field, root in (('Root', b'/'), ('Sibling', b'/dir2')):
    fs = handle(user, keyring)
    try:
        fs.mount(mount_root=root, filesystem_name=name.encode())
    except cephfs.Error as error:
        if code(error) != 'EPERM':
            raise
        out[field] = code(error)
    else:
        raise RuntimeError('unexpected mount of ' + root.decode())
    finally:
        fs.shutdown()

fs = handle(user, keyring)
fs.mount(mount_root=b'/dir1', filesystem_name=name.encode())
if phase == 'delete':
    fs.unlink(b'/child/file')
    fs.rmdir(b'/child')
    out['Deleted'] = True
out['Live'] = read(fs, '/child/file')
path = '/.snap/before-delete/child/file'
out['Snapshot'] = read(fs, path)
try:
    out['Size'] = fs.stat(path.encode()).st_size
except cephfs.Error as error:
    out['StatError'] = code(error)
fs.unmount()
fs.shutdown()
print('PROBE ' + json.dumps(out))
`

const cleanup = CephFSIsolationPreamble + `
fs = handle()
fs.mount(filesystem_name=sys.argv[1].encode())
for path in (b'/dir1/.snap/before-delete', b'/dir1', b'/dir2'):
    fs.rmdir(path)
fs.unmount()
fs.shutdown()
`
