"""Prints the content of a file.

Arguments: filesystem, path.
"""
import sys

import cephfs

filesystem, path = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fd = fs.open(path, "r")
print(fs.read(fd, 0, 4096).decode())
fs.close(fd)
fs.unmount()
fs.shutdown()
