"""Reads files in a snapshot. Prints a JSON object with the ID of the snapshot and with the
inode number, the size and the SHA-256 of each file. If there is no such snapshot, the ID is 0
and there are no files.

Arguments: filesystem, directory, snapshot, names of the files.
"""
import hashlib
import json
import os
import sys

import cephfs

filesystem, directory, snapshot, *names = sys.argv[1:]
root = f"{directory}/.snap/{snapshot}"


def read(path):
    digest, size = hashlib.sha256(), 0
    fd = fs.open(path, os.O_RDONLY)
    while True:
        data = fs.read(fd, size, 1 << 20)
        if not data:
            break
        digest.update(data)
        size += len(data)
    fs.close(fd)
    status = fs.stat(path)
    if status.st_size != size:
        sys.exit("%s has the size %d, but %d bytes" % (path, status.st_size, size))
    return {"inode": status.st_ino, "size": size, "sha256": digest.hexdigest()}


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
result = {"id": 0, "files": {}}
try:
    result["id"] = fs.snap_info(root)["id"]
except cephfs.ObjectNotFound:
    pass
if result["id"]:
    result["files"] = {name: read(f"{root}/{name}") for name in names}
print(json.dumps(result))
fs.unmount()
fs.shutdown()
