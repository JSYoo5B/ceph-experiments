"""Writes a file in the filesystem argv[1] and calls fsync.

With argv[2] = "delegated" the program holds a write delegation for the file. It
uses the low-level API of libcephfs, for which there is no Python binding, and
prints whether fsync answered in 30 seconds, and its result.
"""
import ctypes
import json
import os
import sys
import threading

DELEGATION_WR = 2

lib = ctypes.CDLL("libcephfs.so.2")
lib.ceph_mount_perms.restype = ctypes.c_void_p
lib.ceph_ll_write.argtypes = [ctypes.c_void_p, ctypes.c_void_p, ctypes.c_int64, ctypes.c_uint64, ctypes.c_char_p]


def check(name, result, want=0):
    if result != want:
        sys.exit("%s: %d" % (name, result))


mount = ctypes.c_void_p()
check("create", lib.ceph_create(ctypes.byref(mount), None))
check("conf_read_file", lib.ceph_conf_read_file(mount, b"/etc/ceph/ceph.conf"))
# Only a client without the object cacher waits for the capability references.
check("conf_set", lib.ceph_conf_set(mount, b"client_oc", b"false"))
check("select_filesystem", lib.ceph_select_filesystem(mount, sys.argv[1].encode()))
check("mount", lib.ceph_mount(mount, b"/"))
check("set_deleg_timeout", lib.ceph_set_deleg_timeout(mount, 30))
root, inode, handle = ctypes.c_void_p(), ctypes.c_void_p(), ctypes.c_void_p()
check("lookup_root", lib.ceph_ll_lookup_root(mount, ctypes.byref(root)))
# Larger than any struct ceph_statx.
statx = ctypes.create_string_buffer(4096)
check("create", lib.ceph_ll_create(
    mount, root, sys.argv[2].encode(), 0o644, os.O_CREAT | os.O_EXCL | os.O_RDWR,
    ctypes.byref(inode), ctypes.byref(handle), statx, 0, 0, ctypes.c_void_p(lib.ceph_mount_perms(mount))))
recall = ctypes.CFUNCTYPE(None, ctypes.c_void_p, ctypes.c_void_p)(lambda fh, private: None)
if sys.argv[2] == "delegated":
    check("delegation", lib.ceph_ll_delegation(mount, handle, DELEGATION_WR, recall, None))
data = b"x" * 4096
check("write", lib.ceph_ll_write(mount, handle, 0, len(data), data), len(data))

results = []
thread = threading.Thread(target=lambda: results.append(lib.ceph_ll_fsync(mount, handle, 0)), daemon=True)
thread.start()
thread.join(30)
print(json.dumps({"answered": len(results) == 1, "result": results[0] if results else 0}), flush=True)
# A regular exit would wait for the fsync.
os._exit(0)
