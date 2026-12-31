"""Lists a directory in a snapshot, reads the differences between two snapshots and lists the
directory again, all with one client. Prints a JSON object with the three results. An entry of
a listing has the name and the position that the client gives as the next one, and an entry of
the differences the name and the ID of the snapshot.

Arguments: filesystem, directory with the snapshots, directory in it, older snapshot, newer
snapshot. The newer one is listed.
"""
import json
import sys

import cephfs

filesystem, root, directory, older, newer = sys.argv[1:]


def names_with_positions():
    entries = []
    handle = fs.opendir(f"{root}/.snap/{newer}/{directory}")
    while True:
        item = fs.readdir(handle)
        if item is None:
            break
        if item.d_name not in (b".", b".."):
            entries.append({"name": item.d_name.decode(), "next": item.d_off})
    fs.closedir(handle)
    return entries


def differences():
    entries = []
    handle = fs.opensnapdiff(root.encode(), directory.encode(), older.encode(), newer.encode())
    while True:
        item = handle.readdir()
        if item is None:
            break
        if item.d_name not in (b".", b".."):
            entries.append({"name": item.d_name.decode(), "snap": item.d_snapid})
    handle.close()
    return entries


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
# 1. List the newer snapshot.
before = names_with_positions()
# 2. Read the differences between the snapshots to the end.
diff = differences()
# 3. List the newer snapshot again, through a new handle.
after = names_with_positions()
fs.unmount()
fs.shutdown()
print(json.dumps({"before": before, "diff": diff, "after": after}))
