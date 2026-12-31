"""Makes files in the root and in directories, which it makes too. Each file has its path as
its data.

Arguments: filesystem, number of files in each directory, directories.
"""
import os
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
for directory in sys.argv[3:]:
    if directory != "/":
        fs.mkdir(directory, 0o755)
    for i in range(int(sys.argv[2])):
        path = "%s/file-%d" % (directory.rstrip("/"), i)
        file = fs.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
        fs.write(file, path.encode(), 0)
        fs.fsync(file, 0)
        fs.close(file)
fs.shutdown()
