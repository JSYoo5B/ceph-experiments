"""Creates a directory with empty files.

Arguments: filesystem, directory, names of the files.
"""
import os
import sys

import cephfs

filesystem, directory, *names = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(directory, 0o755)
for name in names:
    fs.close(fs.open(f"{directory}/{name}", os.O_CREAT | os.O_WRONLY, 0o644))
fs.shutdown()
