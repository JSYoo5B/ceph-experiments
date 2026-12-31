"""Replaces the content of a file with a repeated text and prints the SHA-256 of it.

Arguments: filesystem, path, text, number of bytes.
"""
import hashlib
import os
import sys

import cephfs

filesystem, path, text, size = sys.argv[1], sys.argv[2], sys.argv[3].encode(), int(sys.argv[4])
data = (text * (size // len(text) + 1))[:size]

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fd = fs.open(path, os.O_WRONLY | os.O_CREAT | os.O_TRUNC, 0o644)
fs.write(fd, data, 0)
fs.fsync(fd, 0)
fs.close(fd)
fs.unmount()
fs.shutdown()
print(hashlib.sha256(data).hexdigest())
