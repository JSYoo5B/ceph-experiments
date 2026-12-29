"""Makes a tree or lists the trash in the filesystem argv[1].

"make" creates argv[4] nested directories below the path argv[3] with a file in the
last one. "trash" prints the names in the trash directory of the volumes module.
"""
import json
import os
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
if sys.argv[2] == "make":
    path = sys.argv[3].encode()
    for _ in range(int(sys.argv[4])):
        path += b"/d"
        fs.mkdir(path, 0o755)
    file = fs.open(path + b"/file", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
    fs.write(file, b"data", 0)
    fs.fsync(file, 0)
    fs.close(file)
    names = [path.count(b"/d")]
else:
    names = []
    with fs.opendir(b"/volumes/_deleting") as directory:
        entry = fs.readdir(directory)
        while entry:
            if entry.d_name not in (b".", b".."):
                names.append(entry.d_name.decode())
            entry = fs.readdir(directory)
fs.shutdown()
print(json.dumps(names))
