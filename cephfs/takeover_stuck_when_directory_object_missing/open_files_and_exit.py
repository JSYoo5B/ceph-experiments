"""Creates files in a new directory and ends without closing them, so the MDS keeps them as
open files of a lost client. Prints the inode number of the directory in hexadecimal.

Arguments: filesystem, directory, number of files.
"""
import os
import sys

import cephfs

filesystem, directory, count = sys.argv[1], sys.argv[2], int(sys.argv[3])
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(directory, 0o755)
for number in range(count):
    fd = fs.open(f"{directory}/file-{number}", os.O_CREAT | os.O_RDWR, 0o644)
    fs.write(fd, b"content", 0)
    fs.fsync(fd, 0)
print("%x" % fs.stat(directory).st_ino, flush=True)
# Without the cleanup of libcephfs, which would close the files.
os._exit(0)
