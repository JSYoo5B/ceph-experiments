"""Two clients, A and B, take a shared lock on a file and unlock it. Then B asks for an
exclusive lock.

Arguments: filesystem, "true" if A waits for an exclusive lock when it unlocks the file.
Both clients are in this process, because their locks end with it. The Python binding of
libcephfs has no flock, so the calls go to the C library.
"""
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


upgrade_first = sys.argv[2] == "true"
report = {"upgrade_waited": False, "upgrade_interrupted": False}

# 1. Both take a shared lock.
a, b = Client(1), Client(2)
for client in (a, b):
    client.open(b"/file")
    check(client.flock(fcntl.LOCK_SH))

# 2. A asks for an exclusive lock and has to wait for B.
if upgrade_first:
    results = []
    upgrade = threading.Thread(target=lambda: results.append(a.flock(fcntl.LOCK_EX)), daemon=True)
    upgrade.start()
    upgrade.join(5)
    report["upgrade_waited"] = upgrade.is_alive()

# 3. A unlocks the file, which also ends its wait.
check(a.flock(fcntl.LOCK_UN))
if upgrade_first:
    upgrade.join(30)
    report["upgrade_interrupted"] = results == [-errno.EINTR]

# 4. B unlocks the file.
check(b.flock(fcntl.LOCK_UN))

# 5. B asks for an exclusive lock.
report["exclusive_afterwards"] = b.exclusive()

print(json.dumps(report), flush=True)
# A thread may still wait in the library.
os._exit(0)
