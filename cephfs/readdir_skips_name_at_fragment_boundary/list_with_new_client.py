"""Lists directories one after another with one new client. Prints a JSON list with the names
in each of them.

Arguments: filesystem, directories.
"""
import json
import sys

import cephfs

filesystem, *directories = sys.argv[1:]


def names(path):
    found = []
    with fs.opendir(path) as listing:
        while True:
            entry = listing.readdir()
            if not entry:
                break
            if entry.d_name not in (b".", b".."):
                found.append(entry.d_name.decode())
    return found


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
print(json.dumps([names(directory) for directory in directories]))
fs.shutdown()
