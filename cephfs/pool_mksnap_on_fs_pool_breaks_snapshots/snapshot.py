"""Overwrites a file after a snapshot of its directory argv[2] in filesystem argv[1].

Prints how many bytes of the first and of the second data the snapshot has.
"""
import json
import os
import sys

import cephfs

SIZE = 4 << 20


def mount():
    fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
    fs.conf_set("client_mount_timeout", "30")
    fs.mount(filesystem_name=sys.argv[1].encode())
    return fs


def write(fs, path, data):
    fd = fs.open(path, os.O_CREAT | os.O_WRONLY, 0o644)
    if fs.write(fd, data, 0) != len(data):
        raise RuntimeError("short write")
    fs.fsync(fd, 0)
    fs.close(fd)


directory = sys.argv[2].encode()
fs = mount()
fs.mkdir(directory, 0o755)
write(fs, directory + b"/file", b"A" * SIZE)
fs.mkdir(directory + b"/.snap/snapshot", 0o755)
write(fs, directory + b"/file", b"B" * SIZE)
fs.unmount()
fs.shutdown()

fs = mount()
fd = fs.open(directory + b"/.snap/snapshot/file", os.O_RDONLY, 0)
data = b""
while len(data) < SIZE:
    chunk = fs.read(fd, len(data), SIZE - len(data))
    if not chunk:
        break
    data += chunk
fs.close(fd)
fs.unmount()
fs.shutdown()
print(json.dumps({"first": data.count(b"A"), "second": data.count(b"B"), "size": len(data)}))
