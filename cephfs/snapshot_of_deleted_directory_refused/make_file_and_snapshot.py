"""Makes a directory with a child as the administrator, writes a file into the child and
takes a snapshot of the directory.

Arguments: filesystem, directory, child, file, content of the file, snapshot.
"""
import sys

import cephfs

filesystem, directory, child, name, content, snapshot = sys.argv[1:]
child = directory + "/" + child
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(directory, 0o755)
fs.mkdir(child, 0o755)
fd = fs.open(child + "/" + name, "w", 0o644)
fs.write(fd, content.encode(), 0)
fs.fsync(fd, 0)
fs.close(fd)
fs.mkdir(directory + "/.snap/" + snapshot, 0o755)
fs.unmount()
fs.shutdown()
