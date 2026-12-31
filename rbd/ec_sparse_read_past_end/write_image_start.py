"""Writes data without a zero to the start of an RBD image.

Arguments: pool, image, number of bytes.
"""
import sys

import rados
import rbd

pool, name, size = sys.argv[1], sys.argv[2], int(sys.argv[3])
with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster:
    with cluster.open_ioctx(pool) as ioctx, rbd.Image(ioctx, name) as image:
        image.write(b"x" * size, 0)
        image.flush()
