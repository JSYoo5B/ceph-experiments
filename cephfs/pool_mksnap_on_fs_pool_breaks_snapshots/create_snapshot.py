"""Creates a CephFS snapshot of a directory.

Arguments: filesystem, directory, snapshot.
"""
import sys

import cephfs

filesystem, directory, snapshot = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(directory + "/.snap/" + snapshot, 0o755)
fs.unmount()
fs.shutdown()
