"""Writes 4 MiB to a new file and at once reads from it through another handle of the same
client. Prints "unflushed" before the read if the client has written data of the file that it
has not sent to the OSDs yet, and then the number of bytes that it has read.

Arguments: filesystem, name of the file, length of the read, "true" if the handle for the read
has O_SYNC. The defect ends this process.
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


filesystem, path, length, sync = sys.argv[1], "/" + sys.argv[2], int(sys.argv[3]), sys.argv[4] == "true"
admin_socket = "/tmp/read-%d.asok" % os.getpid()
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf", conf={"admin_socket": admin_socket})
fs.mount(filesystem_name=filesystem.encode())

# 1. Open the file twice.
writer = fs.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
reader = fs.open(path, os.O_RDONLY | (os.O_SYNC if sync else 0))

# 2. Write without a flush.
fs.write(writer, b"x" * (4 << 20), 0)
if unflushed():
    print("unflushed", flush=True)

# 3. Read through the other handle.
print(len(fs.read(reader, 0, length)), flush=True)
fs.close(reader)
fs.close(writer)
fs.shutdown()
