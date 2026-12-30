"""Reads argv[3] bytes from a file of the filesystem argv[1] and prints their number.

The file has 4 MiB, which the same mount has written and not flushed. With argv[2]
= "sync" the handle for the read has O_SYNC. Before the read it prints "unflushed" if
the client has written data of the file that it has not sent to the OSDs yet.
"""
import json
import os
import socket
import struct
import sys

import cephfs


def unflushed():
    """Asks this client itself, which takes much less time than the 5 seconds after which
    it flushes. It holds a reference to the capability Fb as long as it has such data."""
    with socket.socket(socket.AF_UNIX) as connection:
        connection.connect(admin_socket)
        connection.sendall(json.dumps({"prefix": "dump_cache", "format": "json"}).encode() + b"\0")
        stream = connection.makefile("rb")
        entries = json.loads(stream.read(struct.unpack(">I", stream.read(4))[0]).decode())["cache"]
    return any(ref["cap"] == "Fb" and ref["refs"] > 0
               for entry in entries if entry.get("path", "").endswith(path)
               for ref in entry.get("cap_refs", []))


name, mode, length = sys.argv[1], sys.argv[2], int(sys.argv[3])
admin_socket = "/tmp/read-%d.asok" % os.getpid()
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf", conf={"admin_socket": admin_socket})
fs.mount(filesystem_name=name.encode())
path = "/%s-%d" % (mode, length)
writer = fs.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
reader = fs.open(path, os.O_RDONLY | (os.O_SYNC if mode == "sync" else 0))
fs.write(writer, b"x" * (4 << 20), 0)
if unflushed():
    print("unflushed", flush=True)
print(len(fs.read(reader, 0, length)), flush=True)
fs.close(reader)
fs.close(writer)
fs.shutdown()
