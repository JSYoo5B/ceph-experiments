"""Deauthorizes a key for one of its two subvolumes in the filesystem argv[1].

Prints the capabilities of the key and the result of mounts of the other subvolume, but
never the key.
"""
import json
import os
import subprocess
import sys
import tempfile

import cephfs

FILESYSTEM, USER, DATA = sys.argv[1], "tc-tenant", b"tenant data"


def ceph(*args):
    return subprocess.run(["ceph", *args], check=True, stdout=subprocess.PIPE).stdout


def capabilities():
    entity = json.loads(ceph("auth", "get", "client." + USER, "--format", "json"))[0]
    with open(keyring, "w") as f:
        f.write("[client.%s]\nkey = %s\n" % (USER, entity["key"]))
    return {name: entity["caps"].get(name, "") for name in ("mon", "mds", "osd")}


def use(flags):
    """Mounts s1 with the key and writes or reads a file there."""
    fs = cephfs.LibCephFS(auth_id=USER, conffile="/etc/ceph/ceph.conf")
    fs.conf_set("keyring", keyring)
    fs.conf_set("client_mount_timeout", "20")
    try:
        fs.mount(mount_root=paths["s1"], filesystem_name=FILESYSTEM.encode())
    except cephfs.Error as error:
        return {"mounted": False, "error": str(error)}
    try:
        fd = fs.open(b"/file", flags, 0o644)
        if flags & os.O_CREAT:
            fs.write(fd, DATA, 0)
            fs.fsync(fd, 0)
        data = fs.read(fd, 0, 100)
        fs.close(fd)
        return {"mounted": True, "data": data == DATA}
    finally:
        fs.unmount()
        fs.shutdown()


with tempfile.TemporaryDirectory() as directory:
    keyring = os.path.join(directory, "keyring")
    paths = {}
    for name in ("s1", "s2"):
        ceph("fs", "subvolume", "create", FILESYSTEM, name, "--mode", "777")
        paths[name] = ceph("fs", "subvolume", "getpath", FILESYSTEM, name).strip()
        ceph("fs", "subvolume", "authorize", FILESYSTEM, name, USER)
    result = {"s1": paths["s1"].decode(), "s2": paths["s2"].decode()}
    result["before"] = {"caps": capabilities(), "use": use(os.O_CREAT | os.O_RDWR)}
    ceph("fs", "subvolume", "deauthorize", FILESYSTEM, "s2", USER)
    result["after"] = {"caps": capabilities(), "use": use(os.O_RDONLY)}
print(json.dumps(result))
