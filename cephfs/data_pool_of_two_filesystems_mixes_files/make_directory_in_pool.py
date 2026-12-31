"""Makes a directory whose files have their data in a pool. Prints the pool that the
directory has then.

Arguments: filesystem, directory, pool.
"""
import sys
import time

import cephfs

filesystem, directory, pool = sys.argv[1:]
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=filesystem.encode())
fs.mkdir(directory, 0o755)
# The MDS refuses a pool until it has the map that adds it to the filesystem.
for attempt in range(30):
    try:
        fs.setxattr(directory, "ceph.dir.layout.pool", pool.encode(), 0)
        break
    except cephfs.InvalidValue:
        time.sleep(1)
print(fs.getxattr(directory, "ceph.dir.layout.pool").decode())
fs.unmount()
fs.shutdown()
