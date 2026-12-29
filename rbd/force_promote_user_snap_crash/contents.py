"""Prints the SHA-256 of the image argv[2] in pool argv[1] and of its last complete mirror snapshot."""
import hashlib
import json
import sys

import rados
import rbd

cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.connect()
pool = cluster.open_ioctx(sys.argv[1])
with rbd.Image(pool, sys.argv[2], read_only=True) as image:
    head = image.read(0, image.size())
    complete = [s["id"] for s in image.list_snaps() if s.get("mirror", {}).get("complete")]
    image.set_snap_by_id(complete[-1])
    snapshot = image.read(0, image.size())
print(json.dumps({"head": hashlib.sha256(head).hexdigest(), "snapshot": hashlib.sha256(snapshot).hexdigest()}))
pool.close()
cluster.shutdown()
