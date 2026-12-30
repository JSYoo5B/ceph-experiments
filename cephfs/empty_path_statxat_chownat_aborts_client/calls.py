# Calls ceph_statxat and ceph_chownat of libcephfs on a directory that is open,
# first with the name of a file in it and then with an empty path. Only
# ceph_chownat gets AT_EMPTY_PATH: the affected versions refuse this flag in
# ceph_statxat before they look at the path. Each call runs in a process of its
# own with its own mount, so that an abort ends only that process. Prints for each call the signal that ended
# its process, the return value and the owner that the call read or set.
import ctypes
import json
import os
import sys

filesystem = sys.argv[1].encode()
AT_EMPTY_PATH = 0x1000
BASIC_STATS = 0x7FF
OWNER = 1234


def call(operation, name):
    lib = ctypes.CDLL("libcephfs.so.2")
    mount = ctypes.c_void_p()

    def check(result, what):
        if result < 0:
            raise RuntimeError("%s: %d" % (what, result))
        return result

    check(-lib.ceph_create(ctypes.byref(mount), b"admin"), "create")
    check(lib.ceph_conf_read_file(mount, b"/etc/ceph/ceph.conf"), "configuration")
    check(lib.ceph_conf_set(mount, b"client_permissions", b"false"), "permissions")
    check(lib.ceph_select_filesystem(mount, filesystem), "filesystem")
    check(lib.ceph_mount(mount, b"/"), "mount")
    # The directory and the file stay for the next call.
    lib.ceph_mkdir(mount, b"/dir", 0o755)
    file = check(lib.ceph_open(mount, b"/dir/file", os.O_CREAT | os.O_WRONLY, 0o644), "file")
    check(lib.ceph_close(mount, file), "close")
    directory = check(lib.ceph_open(mount, b"/dir", os.O_RDONLY | os.O_DIRECTORY, 0), "directory")
    # struct ceph_statx starts with mask, blksize, nlink, uid and gid.
    stat = (ctypes.c_uint32 * 128)()
    if operation == "statxat":
        result = lib.ceph_statxat(mount, directory, name, stat, BASIC_STATS, 0)
    else:
        result = lib.ceph_chownat(mount, directory, name, OWNER, OWNER, 0 if name else AT_EMPTY_PATH)
        path = b"/dir/" + name if name else b"/dir"
        check(lib.ceph_statx(mount, path, stat, BASIC_STATS, 0), "statx")
    lib.ceph_unmount(mount)
    return {"result": result, "owner": stat[3]}


calls = []
for operation, name in (("statxat", b"file"), ("chownat", b"file"), ("statxat", b""), ("chownat", b"")):
    reader, writer = os.pipe()
    child = os.fork()
    if child == 0:
        os.close(reader)
        os.write(writer, json.dumps(call(operation, name)).encode())
        os._exit(0)
    os.close(writer)
    with os.fdopen(reader) as pipe:
        answer = pipe.read()
    status = os.waitpid(child, 0)[1]
    seen = {"operation": operation, "empty": not name, "signal": os.WTERMSIG(status) if os.WIFSIGNALED(status) else 0}
    if status == 0:
        seen.update(json.loads(answer))
    elif not seen["signal"]:
        sys.exit("%s of %r ended with status %d" % (operation, name, status))
    calls.append(seen)
print(json.dumps(calls))
