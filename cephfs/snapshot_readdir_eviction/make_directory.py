"""Makes a directory. In a ".snap" directory this makes a snapshot.

Arguments: filesystem, path.
"""
import sys

import cephfs

filesystem, path = sys.argv[1:]

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(path, 0o755)
fs.unmount()
fs.shutdown()
