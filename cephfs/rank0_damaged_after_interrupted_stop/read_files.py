"""Reads files. Prints a JSON object with the content of each file by its path.

Arguments: filesystem, files.
"""
import json
import os
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
contents = {}
for path in sys.argv[2:]:
    fd = fs.open(path, os.O_RDONLY)
    contents[path] = fs.read(fd, 0, 1 << 20).decode()
    fs.close(fd)
fs.unmount()
fs.shutdown()
print(json.dumps(contents))
