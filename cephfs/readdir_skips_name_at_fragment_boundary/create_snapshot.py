"""Creates a CephFS snapshot of a directory.

Arguments: filesystem, directory, snapshot.
"""
import sys

import cephfs

filesystem, directory, snapshot = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(f"{directory}/.snap/{snapshot}", 0o755)
fs.shutdown()
