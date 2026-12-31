"""Reads the directory of each operation with a new client. Prints a JSON object with what its
names are.

Arguments: filesystem, directory of the case, operations.
"""
import json
import stat
import sys

import cephfs

filesystem, root, *operations = sys.argv[1:]
KINDS = {stat.S_IFDIR: "directory", stat.S_IFLNK: "symlink", stat.S_IFREG: "file"}


def entry(path):
    try:
        status = fs.lstat(path)
    except cephfs.ObjectNotFound:
        return {"type": ""}
    kind = KINDS.get(stat.S_IFMT(status.st_mode), oct(status.st_mode))
    target = fs.readlink(path, 4096).decode() if kind == "symlink" else ""
    return {"type": kind, "inode": status.st_ino, "target": target}


def names(path):
    found = []
    with fs.opendir(path) as listing:
        while True:
            item = listing.readdir()
            if not item:
                break
            if item.d_name not in (b".", b".."):
                found.append(item.d_name.decode())
    return found


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
directories = {}
for operation in operations:
    directory = root + "/" + operation
    directories[operation] = {
        "name": entry(directory + "/name"),
        "source": entry(directory + "/source"),
        "kept": entry(directory + "/kept"),
        "absent": entry(directory + "/there/absent"),
        "there": names(directory + "/there"),
    }
print(json.dumps(directories))
fs.unmount()
fs.shutdown()
