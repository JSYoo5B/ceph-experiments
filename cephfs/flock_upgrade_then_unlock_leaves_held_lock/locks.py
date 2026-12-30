# Two clients lock files with libcephfs, whose Python binding has no flock. Prints whether the
# second one gets an exclusive lock after both have unlocked.
import ctypes
import errno
import fcntl
import json
import os
import sys
import threading
import time

import cephfs

lib = ctypes.CDLL(cephfs.__file__)
handle = ctypes.c_void_p
for name, args in {
    "ceph_create": [ctypes.POINTER(handle), ctypes.c_char_p],
    "ceph_conf_read_file": [handle, ctypes.c_char_p],
    "ceph_select_filesystem": [handle, ctypes.c_char_p],
    "ceph_mount": [handle, ctypes.c_char_p],
    "ceph_open": [handle, ctypes.c_char_p, ctypes.c_int, ctypes.c_uint],
    "ceph_flock": [handle, ctypes.c_int, ctypes.c_int, ctypes.c_uint64],
}.items():
    getattr(lib, name).argtypes = args


def check(result):
    if result < 0:
        raise OSError(-result, os.strerror(-result))
    return result


class Client:
    def __init__(self, owner):
        self.owner, self.mount = owner, handle()
        check(lib.ceph_create(ctypes.byref(self.mount), None))
        check(lib.ceph_conf_read_file(self.mount, b"/etc/ceph/ceph.conf"))
        check(lib.ceph_select_filesystem(self.mount, sys.argv[1].encode()))
        check(lib.ceph_mount(self.mount, b"/"))

    def open(self, path):
        self.fd = check(lib.ceph_open(self.mount, path, os.O_RDWR | os.O_CREAT, 0o600))

    def flock(self, operation):
        return lib.ceph_flock(self.mount, self.fd, operation, self.owner)

    def exclusive(self):
        # The library cannot end a waiting call, so this asks again and again.
        for _ in range(30):
            result = self.flock(fcntl.LOCK_EX | fcntl.LOCK_NB)
            if result != -errno.EAGAIN:
                check(result)
                return True
            time.sleep(1)
        return False


a, b = Client(1), Client(2)
report = {}
for path, upgrade in ((b"/control", False), (b"/upgrade", True)):
    for client in (a, b):
        client.open(path)
        check(client.flock(fcntl.LOCK_SH))
    if upgrade:
        results = []
        thread = threading.Thread(target=lambda: results.append(a.flock(fcntl.LOCK_EX)), daemon=True)
        thread.start()
        thread.join(5)
        report["Waited"] = thread.is_alive()
    check(a.flock(fcntl.LOCK_UN))
    if upgrade:
        thread.join(30)
        report["Interrupted"] = results == [-errno.EINTR]
    check(b.flock(fcntl.LOCK_UN))
    report["Exclusive" if upgrade else "Control"] = b.exclusive()
print(json.dumps(report), flush=True)
# A thread may still wait in the library.
os._exit(0)
