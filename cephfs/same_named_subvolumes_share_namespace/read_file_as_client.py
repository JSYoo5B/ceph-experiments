"""Reads a file as a client and prints it. Any error ends the program.

Arguments: client, its keyring, filesystem, directory to mount, file.
"""
import sys

import cephfs

user, keyring, filesystem, root, path = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf", auth_id=user)
fs.conf_set("keyring", keyring)
fs.conf_set("client_mount_timeout", "20")
fs.mount(mount_root=root.encode(), filesystem_name=filesystem.encode())
fd = fs.open(path, "r")
print(fs.read(fd, 0, 64).decode())
fs.close(fd)
fs.unmount()
fs.shutdown()
