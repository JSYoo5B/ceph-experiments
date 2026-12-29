"""Reads argv[3] bytes from a file of the filesystem argv[1] and prints their number.

The file has 4 MiB, which the same mount has written and not flushed. With argv[2]
= "sync" the handle for the read has O_SYNC.
"""
import os
import sys

import cephfs

name, mode, length = sys.argv[1], sys.argv[2], int(sys.argv[3])
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=name.encode())
path = "/%s-%d" % (mode, length)
writer = fs.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
reader = fs.open(path, os.O_RDONLY | (os.O_SYNC if mode == "sync" else 0))
fs.write(writer, b"x" * (4 << 20), 0)
print(len(fs.read(reader, 0, length)), flush=True)
fs.close(reader)
fs.close(writer)
fs.shutdown()
