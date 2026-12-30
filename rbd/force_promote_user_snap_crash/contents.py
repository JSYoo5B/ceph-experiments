"""Prints the SHA-256 of the last complete mirror snapshot of the image argv[2] in pool argv[1]."""
import hashlib
import sys

import rados
import rbd

cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.connect()
pool = cluster.open_ioctx(sys.argv[1])
with rbd.Image(pool, sys.argv[2], read_only=True) as image:
    complete = [s["id"] for s in image.list_snaps() if s.get("mirror", {}).get("complete")]
    image.set_snap_by_id(complete[-1])
    snapshot = image.read(0, image.size())
print(hashlib.sha256(snapshot).hexdigest())
pool.close()
cluster.shutdown()
