"""Deletes a file and then its directory as a client.

Arguments: client, its keyring, filesystem, directory to mount, directory to delete, file.
"""
import sys

import cephfs

user, keyring, filesystem, root, directory, name = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf", auth_id=user)
fs.conf_set("keyring", keyring)
fs.conf_set("client_mount_timeout", "20")
fs.mount(mount_root=root.encode(), filesystem_name=filesystem.encode())
fs.unlink(directory + "/" + name)
fs.rmdir(directory)
fs.unmount()
fs.shutdown()
