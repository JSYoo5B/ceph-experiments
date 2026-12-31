"""Prints a JSON list with the names of the snapshots of a directory.

Arguments: filesystem, directory.
"""
import json
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=sys.argv[1].encode())
names = []
directory = fs.opendir(sys.argv[2] + "/.snap")
entry = fs.readdir(directory)
while entry:
    names.append(entry.d_name.decode())
    entry = fs.readdir(directory)
fs.closedir(directory)
fs.unmount()
fs.shutdown()
print(json.dumps([name for name in names if name not in (".", "..")]))
