"""Truncates a file to nothing and then extends it without data. Its first object exists
afterwards and is empty.

Arguments: filesystem, file, size to extend it to.
"""
import sys

import cephfs

filesystem, path, size = sys.argv[1], sys.argv[2], int(sys.argv[3])
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fs.truncate(path, 0)
fs.truncate(path, size)
fs.sync_fs()
fs.unmount()
fs.shutdown()
