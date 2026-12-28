# Runs one phase of the experiment in the consumer namespace and prints a proof
# with the cluster and the pool that it used. "prepare" makes the encrypted
# parent and its separately formatted clone and prints their IDs, "flatten" gets
# these IDs, flattens the clone and removes the parent, and "restore" checks the
# restored backup and removes the rest.
import contextlib, errno, sys
import rados, rbd

if not __debug__:
    raise RuntimeError("Python assertions must be enabled")
phase, pool, namespace, entity, keyring, expected_fsid, expected_pool_id, *image_ids = sys.argv[1:]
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

def prepare_clone():
    with session() as (_, io):
        api.create(io, "encrypted-parent", raw_size, old_format=False, features=features, order=20)
        with rbd.Image(io, "encrypted-parent") as parent:
            parent_id = parent.id()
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
    return parent_id, child_id

def flatten_clone(parent_id, child_id):
    with session() as (_, io):
        with rbd.Image(io, "encrypted-parent") as parent:
            assert parent.id() == parent_id, "parent was replaced before the flatten"
        with rbd.Image(io, "encrypted-child") as child:
            assert child.id() == child_id, "clone was replaced before the flatten"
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
            assert child.id() == child_id, "flatten changed the clone's ID"
            child.encryption_load(fmt, child_pass)
            assert child.read(0, len(expected)) == expected, "flattened clone bytes changed"
        verify_and_remove_parent(io)
    with session() as (_, io):
        absent(io, "encrypted-parent")
        with rbd.Image(io, "encrypted-child") as child:
            assert child.id() == child_id
            child.encryption_load(fmt, child_pass)
            assert child.read(0, len(expected)) == expected, "parent removal changed the flattened clone"

if phase == "prepare":
    image_ids = prepare_clone()
    retained = ["encrypted-child", "encrypted-parent"]
elif phase == "flatten":
    flatten_clone(*image_ids)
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
if phase == "prepare":
    print(*image_ids)
