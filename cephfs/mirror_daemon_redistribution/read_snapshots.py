"""Reads the file "payload" in a snapshot of several directories.

Arguments: filesystem, name of the snapshots, directories.
Prints the SHA-256 of every file, or the error if it cannot be read.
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


def read(path):
    fd = fs.open(path, os.O_RDONLY)
    data = b""
    while True:
        chunk = fs.read(fd, len(data), 1 << 20)
        if not chunk:
            fs.close(fd)
            return data
        data += chunk


found = {}
for directory in directories:
    try:
        found[directory] = hashlib.sha256(read(directory + "/.snap/" + snapshot + "/payload")).hexdigest()
    except cephfs.Error as error:
        found[directory] = str(error)
fs.shutdown()
print(json.dumps(found))
