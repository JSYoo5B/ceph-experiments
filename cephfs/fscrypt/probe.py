# The native probe of the experiment, run with python3 in a client container.
# Each command prints one JSON object. It calls the fscrypt ioctls of the Linux
# UAPI directly, so no fscrypt tool is needed.
# The kernel copies a variable-size argument through the pointer; FUSE
# forwards only _IOC_SIZE(cmd) bytes, so for ceph-fuse the probe uses the
# fixed-size request numbers that ceph-fuse's handler accepts (a 24-byte v2
# policy, a 32-byte policy query and a key argument with a 64-byte raw
# key). A master key is read from standard input and never printed; a key
# identifier is a hash of the key and is printed.
import base64, ctypes, json, os, re, stat, sys
import fcntl

def iowr(nr, size): return 0xC0000000 | size << 16 | 0x66 << 8 | nr
def ior(nr, size): return 0x80000000 | size << 16 | 0x66 << 8 | nr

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

def entry(path):
    st = os.lstat(path)
    item = {"name": os.path.basename(path).hex(), "mode": st.st_mode, "size": st.st_size, "ino": st.st_ino, "mtime_ns": st.st_mtime_ns}
    if stat.S_ISREG(st.st_mode):
        try:
            with open(path, "rb") as f:
                item["data"] = f.read().hex()
        except OSError as error:
            item["errno"] = error.errno
    elif stat.S_ISLNK(st.st_mode):
        try:
            item["target"] = os.fsencode(os.readlink(path)).hex()
        except OSError as error:
            item["errno"] = error.errno
    elif stat.S_ISDIR(st.st_mode):
        try:
            item["children"] = len(os.listdir(path))
        except OSError as error:
            item["errno"] = error.errno
    return item

command, args = sys.argv[1], sys.argv[2:]

if command == "requests":
    emit(**REQUESTS)

if command == "admit":
    with open("/proc/self/uid_map") as mapping:
        if mapping.read().split()[:2] != ["0", "0"]:
            sys.exit("CephFS mounts require a rootful Linux engine without UID remapping")
    result = {"kernel": os.uname().release, "machine": os.uname().machine, "ceph_fuse": os.access("/usr/bin/ceph-fuse", os.X_OK)}
    with open("/proc/filesystems") as filesystems:
        types = [line.split()[-1] for line in filesystems if line.strip()]
    result["kernel_ceph"], result["kernel_fuse"] = "ceph" in types, "fuse" in types
    with open("/proc/self/status") as status:
        effective = [line.split()[1] for line in status if line.startswith("CapEff:")][0]
    result["cap_sys_admin"] = bool(int(effective, 16) >> 21 & 1)
    try:
        with open("/proc/self/attr/current") as label:
            result["label"] = label.read().strip("\x00\n ")
    except OSError as error:
        result["label"] = "unreadable: %s" % os.strerror(error.errno)
    try:
        os.close(os.open("/dev/fuse", os.O_RDWR))
    except OSError as error:
        result["device_errno"] = error.errno
    emit(**result)

if command == "kmount":
    # user, filesystem, root, target, extra options. The secret and the MON
    # addresses come from the identity's files and are never printed.
    user, filesystem, root, target, extra = args
    with open("/etc/ceph/ceph.conf") as conf:
        hosts = re.search(r"^\s*mon[ _]host\s*=\s*(.+)$", conf.read(), re.M).group(1)
    addresses = re.findall(r"v2:([0-9.]+:[0-9]+)", hosts)
    if not addresses:
        emit(errno=-1, error="no IPv4 Messenger v2 MON address in mon_host")
    with open("/etc/ceph/ceph.client.%s.keyring" % user) as keyring:
        secret = re.search(r"key\s*=\s*(\S+)", keyring.read()).group(1)
    # A decoded Cephx key starts with its type, little-endian: 1 is AES.
    key_type = int.from_bytes(base64.b64decode(secret)[:2], "little")
    if key_type != 1:
        emit(errno=-1, key_type=key_type, error="the identity's Cephx key is not AES")
    options = "name=%s,secret=%s,mds_namespace=%s,ms_mode=prefer-crc" % (user, secret, filesystem)
    if extra:
        options += "," + extra
    os.makedirs(target, exist_ok=True)
    source = ",".join(addresses) + ":" + root
    libc = ctypes.CDLL("libc.so.6", use_errno=True)
    if libc.mount(source.encode(), target.encode(), b"ceph", 0, options.encode()) != 0:
        emit(errno=ctypes.get_errno(), monitors=len(addresses), key_type=key_type)
    emit(errno=0, monitors=len(addresses), key_type=key_type)

if command == "umount":
    # target, flags (2 is MNT_DETACH)
    libc = ctypes.CDLL("libc.so.6", use_errno=True)
    if libc.umount2(args[0].encode(), int(args[1])) != 0:
        emit(errno=ctypes.get_errno())
    emit(errno=0)

if command == "mounts":
    with open("/proc/mounts") as mounts:
        emit(mounts=[line.split()[1:3] for line in mounts if line.split()[1].startswith(args[0])])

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

if command == "seed":
    # directory, file name, hex data, second file name, link name, link
    # target, subdirectory name
    directory, name, data, second, link, target, sub = args
    path = os.path.join(directory, name)
    for file, content in ((path, bytes.fromhex(data)), (os.path.join(directory, second), bytes.fromhex(data)[::-1])):
        with open(file, "wb") as f:
            f.write(content)
            f.flush()
            os.fsync(f.fileno())
    os.symlink(target, os.path.join(directory, link))
    os.mkdir(os.path.join(directory, sub))
    fd = os.open(directory, os.O_RDONLY)
    os.fsync(fd)
    os.close(fd)
    emit(ino=os.stat(path).st_ino, dir_ino=os.stat(directory).st_ino, size=os.stat(path).st_size)

if command == "inspect":
    # directory, then plaintext names to look up directly
    directory, plain = args[0], args[1:]
    try:
        names = sorted(os.listdir(os.fsencode(directory)))
    except OSError as error:
        emit(errno=error.errno)
    lookups = {}
    for name in plain:
        try:
            os.lstat(os.path.join(directory, name))
            lookups[name] = 0
        except OSError as error:
            lookups[name] = error.errno
    emit(errno=0, entries=[entry(os.path.join(os.fsencode(directory), name)) for name in names], lookups=lookups)

if command == "retain":
    # mode, mount point, identifier, retained file, other file of the same
    # directory. One fd stays open across the first removal of the key.
    mode, point, identifier, retained, other = args
    result = {}
    fd = os.open(retained, os.O_RDONLY)
    size = os.fstat(fd).st_size
    result["before"] = os.pread(fd, size, 0).hex()
    code, out = ioctl(point, REQUESTS[mode]["remove"], spec(identifier) + bytes(24))
    result["remove_errno"], result["remove_flags"] = code, int.from_bytes(out[40:44], "little") if out else None
    code, out = ioctl(point, REQUESTS[mode]["status"], spec(identifier) + bytes(88))
    result["busy_status"] = int.from_bytes(out[64:68], "little") if not code else -code
    try:
        result["retained"] = os.pread(fd, size, 0).hex()
    except OSError as error:
        result["retained_errno"] = error.errno
    try:
        os.close(os.open(other, os.O_RDONLY))
        result["other_errno"] = 0
    except OSError as error:
        result["other_errno"] = error.errno
    os.close(fd)
    code, out = ioctl(point, REQUESTS[mode]["remove"], spec(identifier) + bytes(24))
    result["final_errno"], result["final_flags"] = code, int.from_bytes(out[40:44], "little") if out else None
    code, out = ioctl(point, REQUESTS[mode]["status"], spec(identifier) + bytes(88))
    result["final_status"] = int.from_bytes(out[64:68], "little") if not code else -code
    try:
        os.close(os.open(retained, os.O_RDONLY))
        result["reopen_errno"] = 0
    except OSError as error:
        result["reopen_errno"] = error.errno
    emit(**result)

if command == "mkdir":
    try:
        os.mkdir(args[0])
        emit(errno=0)
    except OSError as error:
        emit(errno=error.errno)

if command == "rmdir":
    try:
        os.rmdir(args[0])
        emit(errno=0)
    except OSError as error:
        emit(errno=error.errno)

emit(errno=-1, error="unknown command " + command)
