"""Writes files and flushes them.

Arguments: filesystem, JSON object with the content of each file by its path.
"""
import json
import os
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
for path, content in json.loads(sys.argv[2]).items():
    fd = fs.open(path, os.O_CREAT | os.O_WRONLY, 0o644)
    fs.write(fd, content.encode(), 0)
    fs.fsync(fd, 0)
    fs.close(fd)
fs.unmount()
fs.shutdown()
