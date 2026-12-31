"""Writes two files into a directory, the second one with the bytes of the first in reverse
order, and makes a symlink and a subdirectory there. Flushes everything. Prints the inode
numbers of the first file and of the directory.

Arguments: directory, first file, its content in hexadecimal digits, second file, symlink, its
target, subdirectory.
"""
import json
import os
import sys

directory, first, content, second, link, target, subdirectory = sys.argv[1:]
content = bytes.fromhex(content)
for name, data in ((first, content), (second, content[::-1])):
    with open(os.path.join(directory, name), "wb") as f:
        f.write(data)
        f.flush()
        os.fsync(f.fileno())
os.symlink(target, os.path.join(directory, link))
os.mkdir(os.path.join(directory, subdirectory))
fd = os.open(directory, os.O_RDONLY)
os.fsync(fd)
os.close(fd)
status = os.stat(os.path.join(directory, first))
if status.st_size != len(content):
    sys.exit("%s has the size %d, want %d" % (first, status.st_size, len(content)))
print(json.dumps({"file": status.st_ino, "directory": os.stat(directory).st_ino}))
