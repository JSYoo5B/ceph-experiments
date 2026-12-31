"""Makes a directory with an empty file.

Arguments: filesystem, path of the directory, name of the file.
"""
import os
import sys

import cephfs

filesystem, directory, name = sys.argv[1:]

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(directory, 0o755)
fs.close(fs.open(directory + "/" + name, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644))
fs.unmount()
fs.shutdown()
