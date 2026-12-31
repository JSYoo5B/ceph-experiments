"""Opens, reads and stats a file as a client. Prints what it gets and the name of each error.

Arguments: client, its keyring, filesystem, directory to mount, file.
"""
import errno
import json
import sys

import cephfs

user, keyring, filesystem, root, path = sys.argv[1:]
result = {}


def attempt(what, operation):
    try:
        operation()
        return True
    except cephfs.Error as error:
        result[what + "Error"] = errno.errorcode[abs(error.args[0])]
        return False


def read():
    fd = fs.open(path, "r")
    result["Content"] = fs.read(fd, 0, 64).decode()
    fs.close(fd)


def stat():
    result["Size"] = fs.stat(path).st_size


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf", auth_id=user)
fs.conf_set("keyring", keyring)
fs.conf_set("client_mount_timeout", "20")
if attempt("Mount", lambda: fs.mount(mount_root=root.encode(), filesystem_name=filesystem.encode())):
    attempt("Open", read)
    attempt("Stat", stat)
    fs.unmount()
fs.shutdown()
print(json.dumps(result))
