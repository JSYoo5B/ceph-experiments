"""Reads the quotas and the statfs of the directories that
make_directories_with_quotas.py has made.

Arguments: filesystem, directory of the case, bytes of all its files. The program waits up to
90 seconds until the MDS has counted these bytes at the directory of the case.
"""
import errno
import json
import sys
import time

import cephfs

filesystem, root, used = sys.argv[1], sys.argv[2], int(sys.argv[3])


def quota(path, name):
    try:
        return int(fs.getxattr(path, "ceph.quota." + name)), True
    except cephfs.Error as error:
        if error.errno != errno.ENODATA:
            raise
        return 0, False


def read(path):
    seen = {"inode": fs.stat(path).st_ino, "rbytes": int(fs.getxattr(path, "ceph.dir.rbytes"))}
    for name in ("max_bytes", "max_files"):
        seen[name], seen[name + "_present"] = quota(path, name)
    stat = fs.statfs(path)
    seen["f_bsize"] = stat["f_bsize"]
    seen["capacity"] = {name: stat[name] for name in ("f_blocks", "f_bfree", "f_bavail")}
    return seen


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
deadline = time.monotonic() + 90
while int(fs.getxattr(root, "ceph.dir.rbytes")) != used and time.monotonic() < deadline:
    time.sleep(2)
print(json.dumps({
    "client": fs.get_instance_id(),
    "client_quota": fs.conf_get("client_quota"),
    "client_quota_df": fs.conf_get("client_quota_df"),
    "unlimited": read(root),
    "parent": read(root + "/parent"),
    "directory": read(root + "/parent/directory"),
}))
fs.unmount()
fs.shutdown()
