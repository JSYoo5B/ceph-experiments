"""Reads a file of write_file_as_client.py as the administrator.

Arguments: filesystem, path, number of bytes that were written. Prints the size of the file
and whether it has exactly these bytes.
"""
import json
import os
import sys

import cephfs

filesystem, path, written = sys.argv[1], sys.argv[2], int(sys.argv[3])

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
size = fs.stat(path).st_size
fd = fs.open(path, os.O_RDONLY, 0)
data = fs.read(fd, 0, written + 1)
fs.close(fd)
fs.unmount()
fs.shutdown()
print(json.dumps({"size": size, "right": data == b"x" * written}))
