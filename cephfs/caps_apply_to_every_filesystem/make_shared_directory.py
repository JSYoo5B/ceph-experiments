"""Makes a directory in which everybody may write, with the file "seed", on each filesystem.
The file has the name of its filesystem as its content.

Arguments: directory, filesystems.
"""
import sys

import cephfs

directory = sys.argv[1]
for name in sys.argv[2:]:
    fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
    fs.mount(filesystem_name=name.encode())
    fs.mkdir(directory, 0o777)
    fs.chmod(directory, 0o777)  # The umask applies to mkdir.
    fd = fs.open(directory + "/seed", "w", 0o644)
    fs.write(fd, name.encode(), 0)
    fs.fsync(fd, 0)
    fs.close(fd)
    fs.unmount()
    fs.shutdown()
