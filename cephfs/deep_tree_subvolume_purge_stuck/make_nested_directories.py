"""Makes nested directories with a file in the last one.

Arguments: filesystem, path of the directory that gets them, number of directories.
"""
import os
import sys

import cephfs

filesystem, path, depth = sys.argv[1], sys.argv[2].encode(), int(sys.argv[3])

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
for _ in range(depth):
    path += b"/d"
    fs.mkdir(path, 0o755)
file = fs.open(path + b"/file", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
fs.write(file, b"data", 0)
fs.fsync(file, 0)
fs.close(file)
fs.shutdown()
