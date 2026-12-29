"""A DNS server for the zone in argv[1], on port 53 of the loopback address.

The zone is a JSON object {"srv": {name: [target, ...]}, "a": {name: address}}.
A reply of more than 512 bytes goes out over TCP only, as RFC 1035 asks for.
"""
import json
import socket
import socketserver
import struct
import sys
import threading

ZONE = json.loads(sys.argv[1])
SRV, A = 33, 1


def encode(name):
    return b"".join(bytes([len(label)]) + label.encode() for label in name.split(".")) + b"\0"


def answer(query):
    labels, at = [], 12
    while query[at]:
        labels.append(query[at + 1:at + 1 + query[at]].decode())
        at += 1 + query[at]
    question = query[12:at + 5]
    name, kind = ".".join(labels).lower(), struct.unpack(">H", query[at + 1:at + 3])[0]
    data = []
    if kind == SRV:
        data = [struct.pack(">HHH", 10, 10, 3300) + encode(target) for target in ZONE["srv"].get(name, [])]
    elif kind == A and name in ZONE["a"]:
        data = [socket.inet_aton(ZONE["a"][name])]
    known = name in ZONE["srv"] or name in ZONE["a"]
    header = query[:2] + struct.pack(">HHHHH", 0x8580 if known else 0x8583, 1, len(data), 0, 0)
    # 0xc00c points to the name in the question.
    return header + question + b"".join(
        struct.pack(">HHHIH", 0xC00C, kind, 1, 60, len(d)) + d for d in data)


class UDP(socketserver.BaseRequestHandler):
    def handle(self):
        query, sock = self.request
        reply = answer(query)
        if len(reply) > 512:
            # Only the question, with the flag that the reply is truncated.
            end = query.index(b"\0", 12) + 5
            reply = query[:2] + struct.pack(">HHHHH", 0x8780, 1, 0, 0, 0) + query[12:end]
        sock.sendto(reply, self.client_address)


class TCP(socketserver.StreamRequestHandler):
    def handle(self):
        while True:
            size = self.rfile.read(2)
            if len(size) < 2:
                return
            reply = answer(self.rfile.read(struct.unpack(">H", size)[0]))
            self.wfile.write(struct.pack(">H", len(reply)) + reply)


socketserver.ThreadingTCPServer.allow_reuse_address = True
tcp = socketserver.ThreadingTCPServer(("127.0.0.1", 53), TCP)
threading.Thread(target=tcp.serve_forever, daemon=True).start()
socketserver.UDPServer(("127.0.0.1", 53), UDP).serve_forever()
