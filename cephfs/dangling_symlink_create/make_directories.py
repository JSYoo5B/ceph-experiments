"""Makes a directory for each operation. It has the files "source" and "kept", the empty
directory "there" and, unless there is to be nothing, a file or a symlink with the name "name".

Arguments: filesystem, directory of the case, "nothing", "file" or "symlink", target of the
symlink, operations. "%s" in the target stands for the directory of the operation.
"""
import os
import sys

import cephfs

filesystem, root, at_name, target, *operations = sys.argv[1:]


def touch(path):
    fs.close(fs.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644))


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(root, 0o755)
for operation in operations:
    directory = root + "/" + operation
    fs.mkdir(directory, 0o755)
    fs.mkdir(directory + "/there", 0o755)
    touch(directory + "/source")
    touch(directory + "/kept")
    if at_name == "file":
        touch(directory + "/name")
    elif at_name == "symlink":
        fs.symlink(target.replace("%s", directory), directory + "/name")
fs.unmount()
fs.shutdown()
