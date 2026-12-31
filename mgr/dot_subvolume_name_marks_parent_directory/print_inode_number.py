"""Prints the inode number of a directory in a CephFS filesystem.

Arguments: filesystem, directory.
"""
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
print(fs.stat(sys.argv[2]).st_ino)
fs.shutdown()
