"""Writes files with a key for any user and one for a single user ID to argv[1].

Prints what the administrator reads after that, but never a key.
"""
import json
import os
import subprocess
import sys
import tempfile

import cephfs

DIRECTORY, OWNER, DATA = "/tenant", 1000, b"x" * (1 << 20)


def mount(user=None, keyring=None):
    fs = cephfs.LibCephFS(auth_id=user, conffile="/etc/ceph/ceph.conf")
    fs.conf_set("client_mount_timeout", "30")
    if keyring:
        fs.conf_set("keyring", keyring)
        fs.conf_set("client_mount_uid", str(OWNER))
        fs.conf_set("client_mount_gid", str(OWNER))
    fs.mount(filesystem_name=sys.argv[1].encode())
    return fs


def close(fs):
    fs.unmount()
    fs.shutdown()


admin = mount()
admin.mkdir(DIRECTORY, 0o755)
admin.chown(DIRECTORY, OWNER, OWNER)
close(admin)
caps = {"any": "", "single": " uid=%d gids=%d" % (OWNER, OWNER)}
with tempfile.TemporaryDirectory() as directory:
    for name, restriction in caps.items():
        keyring = os.path.join(directory, name)
        subprocess.run(["ceph", "auth", "get-or-create", "client.tc-" + name, "mon", "allow r",
                        "mds", "allow r, allow rw path=%s%s" % (DIRECTORY, restriction),
                        "osd", "allow rw", "-o", keyring], check=True)
        fs = mount("tc-" + name, keyring)
        fd = fs.open("%s/%s" % (DIRECTORY, name), os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
        if fs.write(fd, DATA, 0) != len(DATA):
            raise RuntimeError("short write")
        fs.close(fd)
        close(fs)

admin = mount()
result = {}
for name in caps:
    path = "%s/%s" % (DIRECTORY, name)
    fd = admin.open(path, os.O_RDONLY, 0)
    result[name] = {"size": admin.stat(path).st_size, "right": admin.read(fd, 0, len(DATA) + 1) == DATA}
    admin.close(fd)
close(admin)
print(json.dumps(result))
