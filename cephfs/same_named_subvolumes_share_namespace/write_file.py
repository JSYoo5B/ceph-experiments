"""Writes a file as the administrator and prints the name of its first RADOS object.

Arguments: filesystem, file, content.
"""
import sys

import cephfs

filesystem, path, content = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fd = fs.open(path, "w", 0o644)
fs.write(fd, content.encode(), 0)
fs.fsync(fd, 0)
fs.close(fd)
print("%x.00000000" % fs.stat(path).st_ino)
fs.unmount()
fs.shutdown()
