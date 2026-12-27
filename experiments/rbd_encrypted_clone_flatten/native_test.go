package rbd_encrypted_clone_flatten_test

import (
	"bytes"
	"context"
	"fmt"
	"runtime"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/rbd"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"
)

func TestRBDEncryptedCloneFlatten(t *testing.T) {
	image := experiment.Image(t)
	t.Logf("host %s/%s, image %s", runtime.GOOS, runtime.GOARCH, image)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	cluster, admin := harness.NewSingleImageCluster(t, ceph.Run, image, ceph.WithClusterConfig(ceph.ClusterConfig{}.WithOSDCount(1)))
	const pool, namespace = "clone-test", "consumer"
	handle, err := cluster.CreatePool(ctx, ceph.PoolConfig{Name: pool, PGNum: 8, Replicas: 1, MinSize: 1})
	if err != nil {
		t.Fatal(err)
	}
	if err := rbd.InitPool(ctx, cluster, pool); err != nil {
		t.Fatal(err)
	}
	for _, ns := range []string{namespace, "foreign"} {
		if _, err := rbd.CreateNamespace(ctx, cluster, pool, ns); err != nil {
			t.Fatal(err)
		}
	}
	observer, err := ceph.Observe(cluster)
	if err != nil {
		t.Fatal(err)
	}
	if err := observer.WaitForClean(ctx); err != nil {
		t.Fatal(err)
	}
	status, err := observer.Status(ctx)
	if err != nil || status.FSID == "" {
		t.Fatalf("cluster identity: %v, error %v", status.FSID, err)
	}
	state, err := handle.Status(ctx)
	if err != nil || state.ID <= 0 || state.Type != "replicated" || state.Size != 1 || state.MinSize != 1 {
		t.Fatalf("pool: %+v, error %v", state, err)
	}
	const profile = "profile rbd pool=" + pool + " namespace=" + namespace
	identity, err := cluster.CreateClient(ctx, "clone-test", ceph.ClientCaps{Mon: "profile rbd", MGR: profile, OSD: profile})
	if err != nil {
		t.Fatal(err)
	}
	client, err := testcontainers.Run(ctx, image, identity.WithIdentity(), ceph.WithIdleEntrypoint(),
		testcontainers.WithWaitStrategy(wait.ForExec([]string{"python3", "-c", "import rados, rbd"})))
	if client != nil {
		testcontainers.CleanupContainer(t, client)
	}
	if err != nil {
		t.Fatal(err)
	}

	phase := func(name string) {
		t.Helper()
		t.Logf("checking %s", name)
		output := harness.ExecOutput(t, ctx, client, "python3", "-c", runPhase, cloneScript, name, pool, namespace,
			identity.Name(), identity.KeyringPath(), status.FSID, fmt.Sprint(state.ID))
		if !validProof(output, name, status.FSID, state.ID) {
			t.Fatalf("missing %s proof: %s", name, output)
		}
	}
	harness.ExecOutput(t, ctx, admin, "python3", "-c", sentinelScript, pool, "seed")
	phase("flatten")
	var archive bytes.Buffer
	const prefix = pool + "/" + namespace + "/"
	if err := rbd.ExportBackup(ctx, admin, prefix+"encrypted-child", &archive); err != nil {
		t.Fatal(err)
	}
	if err := rbd.RestoreBackup(ctx, admin, prefix+"encrypted-restored", &archive); err != nil {
		t.Fatal(err)
	}
	phase("restore")
	harness.ExecOutput(t, ctx, admin, "python3", "-c", sentinelScript, pool, "verify-and-remove")
	if after, err := handle.Status(ctx); err != nil || after.ID != state.ID {
		t.Fatalf("pool changed: before=%d after=%+v error=%v", state.ID, after, err)
	}
}

// ExecOutput combines stdout and stderr. Keep expected librbd key refusals
// out of the proof stream but forward diagnostics if the probe fails.
const runPhase = `import subprocess, sys
result = subprocess.run([sys.executable, "-c", *sys.argv[1:]], stderr=subprocess.PIPE)
if result.returncode:
    sys.stderr.buffer.write(result.stderr[-8192:])
    sys.exit(1)
`

func validProof(output, phase, fsid string, poolID int64) bool {
	return output == fmt.Sprintf("verified %s %s %d", phase, fsid, poolID)
}

func TestValidProof(t *testing.T) {
	for _, tc := range []struct {
		output string
		want   bool
	}{
		{"verified flatten cluster 1", true},
		{"partial\nverified flatten cluster 1", false},
		{"", false},
		{"verified restore cluster 1", false},
		{"verified flatten other 1", false},
		{"verified flatten cluster 2", false},
		{"verified flatten cluster 1\npartial", false},
	} {
		if got := validProof(tc.output, "flatten", "cluster", 1); got != tc.want {
			t.Errorf("proof %q: got %t", tc.output, got)
		}
	}
}

const sentinelScript = `import rados, rbd, sys
if not __debug__:
    raise RuntimeError("Python assertions must be enabled")
pool, phase = sys.argv[1:]
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf={"rados_mon_op_timeout": "10", "rados_osd_op_timeout": "10"}) as cluster:
    with cluster.open_ioctx(pool) as io:
        api = rbd.RBD()
        for namespace in ["", "foreign"]:
            io.set_namespace(namespace)
            expected = ("untouched-namespace:" + namespace).encode() * 4096
            if phase == "seed":
                api.create(io, "sentinel", 8 << 20, old_format=False, features=rbd.RBD_FEATURE_LAYERING)
                with rbd.Image(io, "sentinel") as image:
                    assert image.write(expected, 0) == len(expected)
                    image.flush()
                    original_id = image.id()
                api.trash_move(io, "sentinel", delay=0)
                assert api.trash_get(io, original_id)["name"] == "sentinel"
            else:
                entries = list(api.trash_list(io))
                assert len(entries) == 1 and entries[0]["name"] == "sentinel", "namespace sentinel missing or extra trash"
                original_id = entries[0]["id"]
                api.trash_restore(io, original_id, "sentinel")
                with rbd.Image(io, "sentinel") as image:
                    assert image.id() == original_id
                    assert image.read(0, len(expected)) == expected, "foreign sentinel bytes changed"
                api.remove(io, "sentinel")

`

const cloneScript = `import contextlib, errno, sys
import rados, rbd

if not __debug__:
    raise RuntimeError("Python assertions must be enabled")
phase, pool, namespace, entity, keyring, expected_fsid, expected_pool_id = sys.argv[1:]
expected_pool_id = int(expected_pool_id)
api = rbd.RBD()
features = rbd.RBD_FEATURE_LAYERING | rbd.RBD_FEATURE_EXCLUSIVE_LOCK
payload = bytes((i * 37 + 17) % 251 + 1 for i in range(2 << 20))
patch = b"changed-child-data" * 4096

def require_passphrase_denied(image, fmt, passphrase, stage):
    # Ceph v20.2.4 test_mock_LoadRequest.cc::WrongPassphrase requires -EPERM.
    # LUKS Header passes crypt_volume_key_get's errno through unchanged; the
    # Python binding maps it to PermissionError with positive errno.EPERM.
    # Invalid format/header, timeout, I/O and unsupported algorithms are not
    # evidence that a passphrase was denied. Never print key/error text.
    try:
        image.encryption_load(fmt, passphrase)
    except rbd.Error as error:
        error_type, actual = type(error).__name__, getattr(error, "errno", None)
        if not isinstance(error, rbd.PermissionError) or actual != errno.EPERM:
            raise AssertionError("unexpected native key rejection: type=%s errno=%s" % (error_type, actual)) from None
        return
    raise AssertionError("native passphrase unexpectedly loaded: " + stage)

@contextlib.contextmanager
def session():
    with rados.Rados(conffile="/etc/ceph/ceph.conf", name=entity,
                     conf={"keyring": keyring, "rados_mon_op_timeout": "10", "rados_osd_op_timeout": "15", "rbd_cache": "false"}) as conn:
        assert conn.get_fsid() == expected_fsid, "connected to another cluster"
        with conn.open_ioctx(pool) as io:
            assert io.get_pool_id() == expected_pool_id, "native pool was replaced"
            io.set_namespace(namespace)
            yield conn, io

def absent(io, name):
    try:
        with rbd.Image(io, name):
            pass
    except rbd.ImageNotFound:
        return
    raise AssertionError("image must be absent: " + name)

def verify_restored_encryption(name, own_pass, other_pass, expected, raw_size):
    # A restored encrypted image is the raw LUKS header and ciphertext with no
    # parent: it opens only with its own secret, and its raw bytes hide the
    # plaintext.
    fmt = rbd.RBD_ENCRYPTION_FORMAT_LUKS2
    with session() as (_, io):
        with rbd.Image(io, name) as raw:
            restored_id = raw.id()
            assert restored_id != "" and raw.size() == raw_size
            assert raw.read(0, 6) == b"LUKS\xba\xbe", "restore lost the LUKS header"
            try:
                raw.parent_id()
            except rbd.ImageNotFound:
                pass
            else:
                raise AssertionError("restored image has a parent")
        with rbd.Image(io, name) as image:
            require_passphrase_denied(image, fmt, other_pass, "other-secret-on-restore")
        with rbd.Image(io, name) as image:
            image.encryption_load(fmt, own_pass)
            header_size = raw_size - image.size()
            assert 0 < header_size < raw_size - len(expected)
            assert image.read(0, len(expected)) == expected, "restored plaintext differs"
        with rbd.Image(io, name) as raw:
            assert raw.read(header_size, 4096) != expected[:4096], "restored raw image contains plaintext"

# Keep both passphrases alive as bytes throughout encryption_load2.
fmt, raw_size = rbd.RBD_ENCRYPTION_FORMAT_LUKS2, 64 << 20
parent_pass, child_pass = b"temporary-fixture-parent-key", b"temporary-fixture-child-key"
expected = patch + payload[len(patch):]

def verify_and_remove_parent(io):
    with rbd.Image(io, "encrypted-parent") as parent:
        parent.encryption_load(fmt, parent_pass)
        assert parent.read(0, len(payload)) == payload, "clone writes reached the parent"
    with rbd.Image(io, "encrypted-parent") as parent:
        parent.unprotect_snap("baseline")
        parent.remove_snap("baseline")
    api.remove(io, "encrypted-parent")

def flatten_clone():
    with session() as (_, io):
        api.create(io, "encrypted-parent", raw_size, old_format=False, features=features, order=20)
        with rbd.Image(io, "encrypted-parent") as parent:
            parent.encryption_format(fmt, parent_pass, rbd.RBD_ENCRYPTION_ALGORITHM_AES256)
        with rbd.Image(io, "encrypted-parent") as parent:
            parent.encryption_load(fmt, parent_pass)
            assert parent.write(payload, 0) == len(payload)
            parent.flush()
            parent.create_snap("baseline")
            parent.protect_snap("baseline")
        # An unformatted clone inherits the parent's encryption: the parent
        # secret alone opens it and child writes stay copy-on-write.
        api.clone(io, "encrypted-parent", "baseline", io, "inherited-child", features=features, order=20)
        with rbd.Image(io, "inherited-child") as child:
            child.encryption_load(fmt, parent_pass)
            assert child.read(0, len(payload)) == payload, "inherited clone lost parent bytes"
            assert child.write(patch, 0) == len(patch)
            child.flush()
            assert child.read(0, len(expected)) == expected
        api.remove(io, "inherited-child")
        # A separately formatted clone needs every explicitly formatted
        # ancestor's secret until it is flattened.
        api.clone(io, "encrypted-parent", "baseline", io, "encrypted-child", features=features, order=20)
        with rbd.Image(io, "encrypted-child") as child:
            child_id = child.id()
            child.encryption_format(fmt, child_pass, rbd.RBD_ENCRYPTION_ALGORITHM_AES256)
        with rbd.Image(io, "encrypted-child") as child:
            require_passphrase_denied(child, fmt, child_pass, "child-secret-only-before-flatten")
        with rbd.Image(io, "encrypted-child") as child:
            child.encryption_load2([(fmt, child_pass), (fmt, parent_pass)])
            assert child.read(0, len(payload)) == payload, "formatted clone lost parent bytes"
            assert child.write(patch, 0) == len(patch)
            child.flush()
            # Flatten only while the whole chain is loaded. A raw flatten
            # copies parent ciphertext the child secret cannot decrypt.
            child.flatten()
            try:
                child.parent_id()
            except rbd.ImageNotFound:
                pass
            else:
                raise AssertionError("flatten retained parent dependency")
    with session() as (_, io):
        with rbd.Image(io, "encrypted-child") as child:
            require_passphrase_denied(child, fmt, parent_pass, "parent-secret-after-flatten")
        with rbd.Image(io, "encrypted-child") as child:
            child.encryption_load(fmt, child_pass)
            assert child.read(0, len(expected)) == expected, "flattened clone bytes changed"
        verify_and_remove_parent(io)
    with session() as (_, io):
        absent(io, "encrypted-parent")
        with rbd.Image(io, "encrypted-child") as child:
            assert child.id() == child_id
            child.encryption_load(fmt, child_pass)
            assert child.read(0, len(expected)) == expected, "parent removal changed the flattened clone"

if phase == "flatten":
    flatten_clone()
    retained = ["encrypted-child"]
elif phase == "restore":
    verify_restored_encryption("encrypted-restored", child_pass, parent_pass, expected, raw_size)
    with session() as (_, io):
        api.remove(io, "encrypted-restored")
        api.remove(io, "encrypted-child")
    retained = []
else:
    raise AssertionError("unknown phase")

with session() as (_, io):
    assert sorted(api.list(io)) == retained and not list(api.trash_list(io)), "unexpected images or trash"
print("verified", phase, expected_fsid, expected_pool_id)
`
