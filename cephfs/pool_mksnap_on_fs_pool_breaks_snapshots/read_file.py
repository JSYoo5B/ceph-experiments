"""Reads a file with a client of its own. Prints how often each letter is in it.

Arguments: filesystem, file.
"""
import collections
import json
import os
import sys

import cephfs

filesystem, path = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fd = fs.open(path, os.O_RDONLY, 0)
data = b""
while True:
    chunk = fs.read(fd, len(data), 4 << 20)
    if not chunk:
        break
    data += chunk
fs.close(fd)
fs.unmount()
fs.shutdown()
print(json.dumps(collections.Counter(data.decode("latin-1"))))
