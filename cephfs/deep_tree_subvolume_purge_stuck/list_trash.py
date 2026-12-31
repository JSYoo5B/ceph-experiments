"""Prints the names in the trash directory of the volumes module of the manager.

Argument: filesystem.
"""
import json
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
names = []
with fs.opendir(b"/volumes/_deleting") as directory:
    entry = fs.readdir(directory)
    while entry:
        if entry.d_name not in (b".", b".."):
            names.append(entry.d_name.decode())
        entry = fs.readdir(directory)
fs.shutdown()
print(json.dumps(names))
