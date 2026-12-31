"""Writes one letter over the beginning of a file, with a client of its own, and flushes it.
Makes the file and its directory if they do not exist.

Arguments: filesystem, file, letter, size.
"""
import os
import sys

import cephfs

filesystem, path, letter, size = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4])
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
try:
    fs.mkdir(os.path.dirname(path), 0o755)
except cephfs.ObjectExists:
    pass
fd = fs.open(path, os.O_CREAT | os.O_WRONLY, 0o640)
if fs.write(fd, letter.encode() * size, 0) != size:
    sys.exit("short write")
fs.fsync(fd, 0)
fs.close(fd)
fs.sync_fs()
fs.unmount()
fs.shutdown()
