"""Calls one of the fscrypt ioctls of the Linux UAPI on a path. Prints a JSON object with the
errno and the answer. No fscrypt tool is needed.

Arguments: command, "kernel" or "fuse" for the client that has the mount, path, arguments of
the command. "requests" has no other arguments and prints the request numbers. "addkey" reads the master key from the standard input. The key is never printed.
Its identifier, a hash of the key, is.

The kernel copies an argument of any size through the pointer. FUSE forwards only
_IOC_SIZE(request) bytes, so for ceph-fuse the program uses the request numbers with a fixed
size that the handler of ceph-fuse accepts: a v2 policy of 24 bytes, a policy query of 32 bytes
and a key argument with a raw key of 64 bytes.
"""
import fcntl
import json
import os
import sys


def iowr(nr, size):
    return 0xC0000000 | size << 16 | 0x66 << 8 | nr


def ior(nr, size):
    return 0x80000000 | size << 16 | 0x66 << 8 | nr


REQUESTS = {
    "kernel": {"set": ior(19, 12), "get": iowr(22, 9), "add": iowr(23, 80), "remove": iowr(24, 64), "status": iowr(26, 128)},
    "fuse": {"set": iowr(19, 24), "get": iowr(22, 32), "add": iowr(23, 144), "remove": iowr(24, 64), "status": iowr(26, 128)},
}
SPEC_IDENTIFIER = 2


def emit(**result):
    print(json.dumps(result))
    sys.exit(0)


def ioctl(path, request, argument):
    try:
        fd = os.open(path, os.O_RDONLY)
    except OSError as error:
        return error.errno, b""
    try:
        buffer = bytearray(argument)
        fcntl.ioctl(fd, request, buffer, True)
        return 0, bytes(buffer)
    except OSError as error:
        return error.errno, b""
    finally:
        os.close(fd)


def spec(identifier):
    return (SPEC_IDENTIFIER).to_bytes(4, "little") + bytes(4) + bytes.fromhex(identifier) + bytes(16)


command, args = sys.argv[1], sys.argv[2:]

if command == "requests":
    emit(**REQUESTS)

if command == "getpolicy":
    mode, path = args
    code, out = ioctl(path, REQUESTS[mode]["get"], (24).to_bytes(8, "little") + bytes(24))
    if code:
        emit(errno=code)
    emit(errno=0, version=out[8], contents=out[9], filenames=out[10], flags=out[11], identifier=out[16:32].hex())

if command == "setpolicy":
    mode, path, identifier = args
    policy = bytes([2, 1, 4, 3]) + bytes(4) + bytes.fromhex(identifier)
    code, _ = ioctl(path, REQUESTS[mode]["set"], policy)
    emit(errno=code)

if command == "addkey":
    mode, path = args
    raw = sys.stdin.buffer.read()
    argument = (SPEC_IDENTIFIER).to_bytes(4, "little") + bytes(36) + len(raw).to_bytes(4, "little") + bytes(4) + bytes(32) + raw
    if mode == "fuse":
        argument += bytes(64 - len(raw))
    code, out = ioctl(path, REQUESTS[mode]["add"], argument)
    if code:
        emit(errno=code)
    emit(errno=0, identifier=out[8:24].hex())

if command == "keystatus":
    mode, path, identifier = args
    code, out = ioctl(path, REQUESTS[mode]["status"], spec(identifier) + bytes(88))
    if code:
        emit(errno=code)
    emit(errno=0, status=int.from_bytes(out[64:68], "little"), flags=int.from_bytes(out[68:72], "little"), users=int.from_bytes(out[72:76], "little"))

if command == "removekey":
    mode, path, identifier = args
    code, out = ioctl(path, REQUESTS[mode]["remove"], spec(identifier) + bytes(24))
    if code:
        emit(errno=code)
    emit(errno=0, flags=int.from_bytes(out[40:44], "little"))

if command == "removekey-while-open":
    # The arguments are the key, a file to keep open and another file of the same directory.
    # The path is the mount point. One process does all of this, because the first file has to
    # stay open:
    #  1. Open the file and read it.
    #  2. Remove the key and ask for its status.
    #  3. Read the open file again, and open the other file.
    #  4. Close the file. Remove the key again and ask for its status.
    #  5. Open the file again.
    mode, point, identifier, held, other = args

    def remove():
        code, out = ioctl(point, REQUESTS[mode]["remove"], spec(identifier) + bytes(24))
        return code, int.from_bytes(out[40:44], "little") if out else None

    def status():
        code, out = ioctl(point, REQUESTS[mode]["status"], spec(identifier) + bytes(88))
        return int.from_bytes(out[64:68], "little") if not code else -code

    def try_open(path):
        try:
            os.close(os.open(path, os.O_RDONLY))
            return 0
        except OSError as error:
            return error.errno

    result = {}
    fd = os.open(held, os.O_RDONLY)
    size = os.fstat(fd).st_size
    result["before"] = os.pread(fd, size, 0).hex()
    result["remove_errno"], result["remove_flags"] = remove()
    result["busy_status"] = status()
    try:
        result["held"] = os.pread(fd, size, 0).hex()
    except OSError as error:
        result["held_errno"] = error.errno
    result["other_errno"] = try_open(other)
    os.close(fd)
    result["final_errno"], result["final_flags"] = remove()
    result["final_status"] = status()
    result["reopen_errno"] = try_open(held)
    emit(**result)

sys.exit("unknown command " + command)
