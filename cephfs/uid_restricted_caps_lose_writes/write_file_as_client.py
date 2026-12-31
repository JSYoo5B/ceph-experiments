"""Writes a new file as a client and unmounts.

Arguments: client, its keyring, ID of the user and of its group, filesystem, path of the
file, number of bytes. Each byte is "x".
"""
import os
import sys

import cephfs

user, keyring, uid, filesystem, path = sys.argv[1:6]
data = b"x" * int(sys.argv[6])

fs = cephfs.LibCephFS(auth_id=user, conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.conf_set("keyring", keyring)
fs.conf_set("client_mount_uid", uid)
fs.conf_set("client_mount_gid", uid)
fs.mount(filesystem_name=filesystem.encode())
fd = fs.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
if fs.write(fd, data, 0) != len(data):
    sys.exit("short write")
fs.close(fd)
fs.unmount()
fs.shutdown()
