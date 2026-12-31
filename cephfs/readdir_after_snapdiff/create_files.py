"""Creates a directory, with its parent, and empty files in it.

Arguments: filesystem, parent, directory in it, names of the files.
"""
import os
import sys

import cephfs

filesystem, parent, directory, *names = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(parent, 0o755)
fs.mkdir(f"{parent}/{directory}", 0o755)
for name in names:
    fs.close(fs.open(f"{parent}/{directory}/{name}", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644))
fs.unmount()
fs.shutdown()
