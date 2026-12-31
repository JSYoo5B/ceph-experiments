"""Makes a directory as the administrator.

Arguments: filesystem, directory.
"""
import sys

import cephfs

filesystem, directory = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(directory, 0o755)
fs.unmount()
fs.shutdown()
