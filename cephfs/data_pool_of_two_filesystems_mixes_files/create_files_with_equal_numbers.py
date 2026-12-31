"""Creates empty files in two filesystems until one of each have the same inode number.
Prints the paths of both and the number.

Arguments: first filesystem, directory in it, second filesystem.
"""
import json
import sys

import cephfs


class Files:
    """Creates files in a directory one after another."""

    def __init__(self, filesystem, directory):
        self.fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
        self.fs.mount(filesystem_name=filesystem.encode())
        self.directory, self.count = directory, 0
        self.create()

    def create(self):
        self.path = "%s/file-%d" % (self.directory.rstrip("/"), self.count)
        self.count += 1
        self.fs.close(self.fs.open(self.path, "w", 0o644))
        self.inode = self.fs.stat(self.path).st_ino

    def close(self):
        self.fs.unmount()
        self.fs.shutdown()


first, second = Files(sys.argv[1], sys.argv[2]), Files(sys.argv[3], "/")
while first.inode != second.inode:
    behind = min(first, second, key=lambda files: files.inode)
    if behind.count == 5000:
        sys.exit("no equal numbers: %x and %x" % (first.inode, second.inode))
    behind.create()
print(json.dumps({"First": first.path, "Second": second.path, "Inode": "%x" % first.inode}))
first.close()
second.close()
