"""Makes or lists the files of the filesystem argv[1].

"make" creates /dir and ten files in it and in the root. "list" prints how many of
these files have their data.
"""
import os
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
paths = [("%s/file-%d" % (parent, i)).encode() for parent in ("", "/dir") for i in range(10)]
if sys.argv[2] == "make":
    fs.mkdir(b"/dir", 0o755)
    for path in paths:
        file = fs.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
        fs.write(file, path, 0)
        fs.fsync(file, 0)
        fs.close(file)
found = 0
for path in paths:
    file = fs.open(path, os.O_RDONLY)
    found += fs.read(file, 0, 4096) == path
    fs.close(file)
fs.shutdown()
print(found)
