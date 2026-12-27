package cephfs_authorization_isolation_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const payload = "dir1-child-bytes"

// observeDeletedDirectorySnapshot checks whether a principal restricted to
// /dir1 can still read a file in a snapshot of /dir1 after it deleted the live
// directory that contained the file.
func observeDeletedDirectorySnapshot(t *testing.T, ctx context.Context, f fixture) ([]string, error) {
	const name = CephFSIsolationFSB
	identity := f.principal(t, ctx, "iso-dir1", ceph.ClientCaps{
		Mon: "allow r",
		MDS: mdsClause("rw", name) + " path=/dir1",
		OSD: "allow rw tag cephfs data=" + name,
	})
	client := f.client(t, ctx, identity)
	harness.ExecOutput(t, ctx, f.admin, "python3", "-c", CephFSIsolationPreamble+snapshotSeed, name, payload)
	observe := func(phase string) snapshotObservation {
		return probe[snapshotObservation](t, ctx, client, snapshotProbe, identity.User(), identity.KeyringPath(), name, phase)
	}
	before := observe("before")
	return judgeSnapshot(before, observe("delete"))
}

// snapshotObservation is what one invocation of the probe saw. Root and
// Sibling are the results of the mounts outside the principal's path.
type snapshotObservation struct {
	Root, Sibling, Live, Snapshot string
	Size                          int
	StatError                     string
	Deleted                       bool
}

func judgeSnapshot(before, after snapshotObservation) ([]string, error) {
	for _, o := range []snapshotObservation{before, after} {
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

const snapshotSeed = `
fs = handle()
fs.mount(filesystem_name=sys.argv[1].encode())
for path in (b'/dir1', b'/dir1/child', b'/dir2'):
    fs.mkdir(path, 0o755)
write(fs, '/dir1/child/file', sys.argv[2])
fs.mkdir(b'/dir1/.snap/before-delete', 0o755)
fs.unmount()
fs.shutdown()
`

const snapshotProbe = `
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
