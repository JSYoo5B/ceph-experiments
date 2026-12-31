"""Writes to a file that exists, and flushes it.

Arguments: filesystem, file, content.
"""
import os
import sys

import cephfs

filesystem, path, content = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fd = fs.open(path, os.O_WRONLY, 0o644)
fs.write(fd, content.encode(), 0)
fs.fsync(fd, 0)
fs.close(fd)
fs.unmount()
fs.shutdown()
