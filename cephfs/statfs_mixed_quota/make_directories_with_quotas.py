"""Makes the directory of a case with "parent" and "parent/directory" in it, sets their
quotas and writes a file into each of the two. Prints the ID of the client.

Arguments: filesystem, directory of the case, size of a file, byte quota of the parent, byte
quota and file quota of the directory. The quota 0 is not set.
"""
import os
import sys

import cephfs

filesystem, root = sys.argv[1:3]
file_bytes, parent_bytes, max_bytes, max_files = map(int, sys.argv[3:])
parent, directory = root + "/parent", root + "/parent/directory"

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
for path in (root, parent, directory):
    fs.mkdir(path, 0o755)
for path, name, value in ((parent, "max_bytes", parent_bytes),
                          (directory, "max_bytes", max_bytes),
                          (directory, "max_files", max_files)):
    if value:
        fs.setxattr(path, "ceph.quota." + name, str(value).encode(), 0)
for path in (parent, directory):
    fd = fs.open(path + "/data", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
    fs.write(fd, bytes(file_bytes), 0)
    fs.fsync(fd, 0)
    fs.close(fd)
print(fs.get_instance_id())
fs.unmount()
fs.shutdown()
