"""Writes or reads the files of the filesystem argv[1]. argv[2] is "write" or "read"."""
import os
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
for n in range(3):
    path, data = f"/file{n}", f"data {n}".encode() * 1000
    if sys.argv[2] == "write":
        fd = fs.open(path, os.O_CREAT | os.O_WRONLY, 0o644)
        fs.write(fd, data, 0)
        fs.fsync(fd, 0)
    else:
        fd = fs.open(path, os.O_RDONLY)
        assert fs.read(fd, 0, 2 * len(data)) == data, path
    fs.close(fd)
fs.unmount()
fs.shutdown()
