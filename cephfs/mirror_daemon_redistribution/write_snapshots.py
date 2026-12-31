"""Writes a new content into directories and takes a snapshot of each.

Arguments: filesystem, name of the snapshots, directories.
The file is "payload" in every directory, and its content depends on the directory and on the
name of the snapshot. Prints the ID of every snapshot and the SHA-256 of the file.
"""
import hashlib
import json
import os
import sys

import cephfs

filesystem, snapshot, *directories = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf", auth_id="admin")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
taken = {}
for directory in directories:
    try:
        fs.mkdir(directory, 0o755)
    except cephfs.ObjectExists:
        pass
    data = (snapshot + ":" + directory + ":").encode() * 1024 + bytes(range(256))
    fd = fs.open(directory + "/payload", os.O_CREAT | os.O_WRONLY | os.O_TRUNC, 0o640)
    written = fs.write(fd, data, 0)
    if written != len(data):
        sys.exit("wrote {} of {} bytes in {}".format(written, len(data), directory))
    fs.fsync(fd, False)
    fs.close(fd)
    fs.sync_fs()
    path = directory + "/.snap/" + snapshot
    fs.mkdir(path, 0o755)
    taken[directory] = {"id": fs.snap_info(path)["id"], "sha256": hashlib.sha256(data).hexdigest()}
fs.shutdown()
print(json.dumps(taken))
