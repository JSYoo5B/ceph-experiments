"""Removes files that make_files.py has made.

Arguments: filesystem, directory, prefix of the names, number of files.
"""
import sys

import cephfs

filesystem, directory, prefix, count = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4])

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
for i in range(count):
    fs.unlink("%s/%s%04d" % (directory, prefix, i))
fs.unmount()
fs.shutdown()
