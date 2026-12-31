"""Fills the start of an image with one byte.

Arguments: pool, image, byte as a letter, number of bytes.
"""
import sys

import rados
import rbd

pool, name, letter, size = sys.argv[1:]
CHUNK = 4 << 20
with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster:
    with cluster.open_ioctx(pool) as ioctx, rbd.Image(ioctx, name) as image:
        for offset in range(0, int(size), CHUNK):
            image.write(letter.encode() * CHUNK, offset)
        image.flush()
