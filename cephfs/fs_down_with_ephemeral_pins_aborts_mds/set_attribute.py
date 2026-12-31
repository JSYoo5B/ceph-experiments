"""Sets an extended attribute.

Arguments: filesystem, path, name and value of the attribute.
"""
import sys

import cephfs

filesystem, path, name, value = sys.argv[1:]

client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
client.conf_set("client_mount_timeout", "60")
client.mount(filesystem_name=filesystem.encode())
client.setxattr(path, name, value.encode(), 0)
client.unmount()
client.shutdown()
