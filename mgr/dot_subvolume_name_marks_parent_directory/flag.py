# Prints whether the MDS takes the directory argv[2] of the filesystem argv[1] for a
# subvolume.
import json
import sys

import cephfs

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.mount(filesystem_name=sys.argv[1].encode())
print(json.dumps(fs.getxattr(sys.argv[2], "ceph.dir.subvolume").decode()))
fs.shutdown()
