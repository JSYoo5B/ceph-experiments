"""Calls ceph_statxat or ceph_chownat of libcephfs with an open directory and a path.

Arguments: filesystem, "statxat" or "chownat", path of the directory, path below it, flags
of the call, owner that ceph_chownat sets. The call runs in a child process with a mount of
its own, so that an abort ends only the child. Prints the signal that ended the child, the
return value and the owner that the call read or set.
"""
import ctypes
import json
import os
import sys

filesystem, operation, directory, name = (os.fsencode(argument) for argument in sys.argv[1:5])
flags, owner = map(int, sys.argv[5:])
BASIC_STATS = 0x7FF


def check(result, what):
    if result < 0:
        raise RuntimeError("%s: %d" % (what, result))
    return result


def call():
    lib = ctypes.CDLL("libcephfs.so.2")
    mount = ctypes.c_void_p()
    check(-lib.ceph_create(ctypes.byref(mount), b"admin"), "create")
    check(lib.ceph_conf_read_file(mount, b"/etc/ceph/ceph.conf"), "configuration")
    check(lib.ceph_conf_set(mount, b"client_permissions", b"false"), "permissions")
    check(lib.ceph_select_filesystem(mount, filesystem), "filesystem")
    check(lib.ceph_mount(mount, b"/"), "mount")
    fd = check(lib.ceph_open(mount, directory, os.O_RDONLY | os.O_DIRECTORY, 0), "directory")
    # struct ceph_statx starts with mask, blksize, nlink, uid and gid.
    stat = (ctypes.c_uint32 * 128)()
    if operation == b"statxat":
        result = lib.ceph_statxat(mount, fd, name, stat, BASIC_STATS, flags)
    else:
        result = lib.ceph_chownat(mount, fd, name, owner, owner, flags)
        path = directory + b"/" + name if name else directory
        check(lib.ceph_statx(mount, path, stat, BASIC_STATS, 0), "statx")
    lib.ceph_unmount(mount)
    return {"result": result, "owner": stat[3]}


reader, writer = os.pipe()
child = os.fork()
if child == 0:
    os.close(reader)
    os.write(writer, json.dumps(call()).encode())
    os._exit(0)
os.close(writer)
with os.fdopen(reader) as pipe:
    answer = pipe.read()
status = os.waitpid(child, 0)[1]
if os.WIFSIGNALED(status):
    print(json.dumps({"signal": os.WTERMSIG(status)}))
elif status == 0:
    print(answer)
else:
    sys.exit("the call ended with status %d" % status)
