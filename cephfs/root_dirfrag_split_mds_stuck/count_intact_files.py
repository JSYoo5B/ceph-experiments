"""Prints how many files of make_files.py have their data.

Arguments: filesystem, number of files in each directory, directories.
"""
import os
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
intact = 0
for directory in sys.argv[3:]:
    for i in range(int(sys.argv[2])):
        path = "%s/file-%d" % (directory.rstrip("/"), i)
        file = fs.open(path, os.O_RDONLY)
        intact += fs.read(file, 0, 4096) == path.encode()
        fs.close(file)
fs.shutdown()
print(intact)
