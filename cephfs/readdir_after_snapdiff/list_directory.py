"""Lists a directory with a new client. Prints a JSON list with each name and the position that
the client gives as the next one.

Arguments: filesystem, directory.
"""
import json
import sys

import cephfs

filesystem, directory = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
entries = []
handle = fs.opendir(directory)
while True:
    item = fs.readdir(handle)
    if item is None:
        break
    if item.d_name not in (b".", b".."):
        entries.append({"name": item.d_name.decode(), "next": item.d_off})
fs.closedir(handle)
fs.unmount()
fs.shutdown()
print(json.dumps(entries))
