"""Creates the files of a directory, takes a snapshot of it, or lists it with a new client.

Arguments: filesystem, "create", "snapshot" or "list", directory, names of the files to create.
"list" prints the names in the directory and in its snapshot.
"""
import json
import os
import sys

import cephfs

filesystem, action, directory, *names = sys.argv[1:]
snapshot = directory + "/.snap/snapshot"


def entries(path):
    found = []
    with fs.opendir(path) as listing:
        while entry := listing.readdir():
            if entry.d_name not in (b".", b".."):
                found.append(entry.d_name.decode())
    return found


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
if action == "create":
    fs.mkdir(directory, 0o755)
    for name in names:
        fs.close(fs.open(f"{directory}/{name}", os.O_CREAT | os.O_WRONLY, 0o644))
elif action == "snapshot":
    fs.mkdir(snapshot, 0o755)
else:
    # The snapshot comes first, so that nothing of the directory is cached.
    print(json.dumps({"snapshot": entries(snapshot), "live": entries(directory)}))
fs.shutdown()
