"""Mounts a filesystem as a client, reads the file "seed" in a directory, creates a file
there and makes a directory. Prints "ok" or the name of the error for each of them.

Arguments: client, its keyring, filesystem, directory.
"""
import errno
import json
import sys

import cephfs

user, keyring, filesystem, directory = sys.argv[1:]


def attempt(operation):
    try:
        operation()
        return "ok"
    except cephfs.Error as error:
        return errno.errorcode[abs(error.args[0])]


def read():
    fd = fs.open(directory + "/seed", "r")
    content = fs.read(fd, 0, 64).decode()
    fs.close(fd)
    if content != filesystem:
        sys.exit("the file has the content %r" % content)


def create():
    fd = fs.open(directory + "/file", "w", 0o644)
    fs.write(fd, b"data", 0)
    fs.fsync(fd, 0)
    fs.close(fd)


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf", auth_id=user)
fs.conf_set("keyring", keyring)
fs.conf_set("client_mount_timeout", "20")
result = {"Mount": attempt(lambda: fs.mount(filesystem_name=filesystem.encode()))}
if result["Mount"] == "ok":
    result["Read"] = attempt(read)
    result["Create"] = attempt(create)
    result["Mkdir"] = attempt(lambda: fs.mkdir(directory + "/directory", 0o755))
    fs.unmount()
fs.shutdown()
print(json.dumps(result))
