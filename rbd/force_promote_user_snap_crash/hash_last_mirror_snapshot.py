"""Prints the SHA-256 of the last complete mirror snapshot of the image argv[1]."""
import hashlib
import sys

import rados
import rbd

pool, name = sys.argv[1].split("/")
cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.connect()
ioctx = cluster.open_ioctx(pool)
with rbd.Image(ioctx, name, read_only=True) as image:
    complete = [s["id"] for s in image.list_snaps() if s.get("mirror", {}).get("complete")]
    image.set_snap_by_id(complete[-1])
    snapshot = image.read(0, image.size())
print(hashlib.sha256(snapshot).hexdigest())
ioctx.close()
cluster.shutdown()
