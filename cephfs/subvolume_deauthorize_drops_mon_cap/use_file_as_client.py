"""Mounts a directory of a filesystem as a client and reads the file "file" in it.

Arguments: client, its keyring, filesystem, path of the directory, "write" if the client
first creates the file, or "read". Prints whether the mount worked, its error, and whether
the file has the right data.
"""
import json
import os
import sys

import cephfs

user, keyring, filesystem, path, action = sys.argv[1:]
DATA = b"tenant data"

fs = cephfs.LibCephFS(auth_id=user, conffile="/etc/ceph/ceph.conf")
fs.conf_set("keyring", keyring)
fs.conf_set("client_mount_timeout", "20")
try:
    fs.mount(mount_root=path.encode(), filesystem_name=filesystem.encode())
except cephfs.Error as error:
    print(json.dumps({"mounted": False, "error": str(error)}))
    sys.exit()
try:
    fd = fs.open(b"/file", os.O_CREAT | os.O_RDWR if action == "write" else os.O_RDONLY, 0o644)
    if action == "write":
        fs.write(fd, DATA, 0)
        fs.fsync(fd, 0)
    data = fs.read(fd, 0, 100)
    fs.close(fd)
finally:
    fs.unmount()
    fs.shutdown()
print(json.dumps({"mounted": True, "data": data == DATA}))
