"""Makes a directory for a user.

Arguments: filesystem, path, ID of the user and of its group.
"""
import sys

import cephfs

filesystem, path, owner = sys.argv[1], sys.argv[2], int(sys.argv[3])

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(path, 0o755)
fs.chown(path, owner, owner)
fs.unmount()
fs.shutdown()
