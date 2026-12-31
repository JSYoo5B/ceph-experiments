"""Makes empty files, and their directory if it does not exist.

Arguments: filesystem, directory, prefix of the names, number of files.
"""
import os
import sys

import cephfs

filesystem, directory, prefix, count = sys.argv[1], sys.argv[2], sys.argv[3], int(sys.argv[4])

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=filesystem.encode())
try:
    fs.stat(directory)
except cephfs.ObjectNotFound:
    fs.mkdir(directory, 0o755)
for i in range(count):
    fs.close(fs.open("%s/%s%04d" % (directory, prefix, i), os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644))
fs.unmount()
fs.shutdown()
