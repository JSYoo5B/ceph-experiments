"""Writes the content of an existing file to the OSDs.

Arguments: filesystem, path, content.
"""
import sys

import cephfs

filesystem, path, content = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fd = fs.open(path, "r+")
fs.write(fd, content.encode(), 0)
fs.fsync(fd, 0)
fs.close(fd)
fs.unmount()
fs.shutdown()
