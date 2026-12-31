"""Prints the content and the number of names of both files after the renames as JSON.

Argument: filesystem.
"""
import json
import os
import sys

import cephfs

client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
client.conf_set("client_mount_timeout", "60")
client.mount(filesystem_name=sys.argv[1].encode())
files = {}
for path in ("/d/A/f", "/d/B/f-link"):
    file = client.open(path, os.O_RDONLY)
    files[path] = {"Content": client.read(file, 0, 100).decode(), "Names": client.stat(path).st_nlink}
    client.close(file)
client.unmount()
client.shutdown()
print(json.dumps(files))
