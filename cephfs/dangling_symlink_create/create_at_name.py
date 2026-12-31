"""Runs each operation at "name" in its directory, with one new client. Prints a JSON object
with the error of each operation, and with what "name" and "there/absent" were before.

Arguments: filesystem, directory of the case, text of the symlink that the operation "symlink"
makes, operations.
"""
import errno
import json
import stat
import sys

import cephfs

filesystem, root, text, *operations = sys.argv[1:]
KINDS = {stat.S_IFDIR: "directory", stat.S_IFLNK: "symlink", stat.S_IFREG: "file"}


def entry(path):
    try:
        status = fs.lstat(path)
    except cephfs.ObjectNotFound:
        return {"type": ""}
    kind = KINDS.get(stat.S_IFMT(status.st_mode), oct(status.st_mode))
    target = fs.readlink(path, 4096).decode() if kind == "symlink" else ""
    return {"type": kind, "inode": status.st_ino, "target": target}


def create(operation, directory):
    path = directory + "/name"
    try:
        if operation == "mkdir":
            fs.mkdir(path, 0o755)
        elif operation == "symlink":
            fs.symlink(text, path)
        elif operation == "link":
            fs.link(directory + "/source", path)
        elif operation == "mknod":
            fs.mknod(path, stat.S_IFREG | 0o644, 0)
        else:
            sys.exit("unknown operation " + operation)
        return ""
    except cephfs.Error as error:
        return errno.errorcode[error.errno]


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
attempts = {}
for operation in operations:
    directory = root + "/" + operation
    # 1. Look at the name and at the missing file.
    attempts[operation] = {"name_before": entry(directory + "/name"),
                           "absent_before": entry(directory + "/there/absent")}
    # 2. Run the operation.
    attempts[operation]["error"] = create(operation, directory)
print(json.dumps(attempts))
fs.unmount()
fs.shutdown()
