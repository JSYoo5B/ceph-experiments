"""Asks the DNS server of the container for the SRV records of a name.

Argument: name. Prints the size of the reply, the number of records in it and where the
first one ends.
"""
import json
import socket
import struct
import sys

with open("/etc/resolv.conf") as conf:
    server = next(line.split()[1] for line in conf if line.startswith("nameserver"))
name = b"".join(bytes([len(label)]) + label.encode() for label in sys.argv[1].split(".")) + b"\0"
query = struct.pack(">HHHHHH", 1, 0x0100, 1, 0, 0, 0) + name + struct.pack(">HH", 33, 1)
with socket.create_connection((server, 53), timeout=10) as connection:
    connection.sendall(struct.pack(">H", len(query)) + query)
    stream = connection.makefile("rb")
    reply = stream.read(struct.unpack(">H", stream.read(2))[0])
# The first record follows the question. Its name is a pointer of two bytes.
size = struct.unpack(">H", reply[len(query) + 10:len(query) + 12])[0]
print(json.dumps({"size": len(reply), "records": struct.unpack(">H", reply[6:8])[0],
                  "first": len(query) + 12 + size}))
