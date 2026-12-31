"""Writes 4 KiB to an image of 8 MiB about 20 times a second, until it is stopped.

Arguments: pool, image. Each write is flushed, so that the OSDs see it at once.
"""
import sys
import time

import rados
import rbd

pool, name = sys.argv[1:]
with rados.Rados(conffile="") as cluster, cluster.open_ioctx(pool) as ioctx, rbd.Image(ioctx, name) as image:
    offset = 0
    while True:
        image.write(b"x" * 4096, offset)
        image.flush()
        offset = (offset + 4096) % (8 << 20)
        time.sleep(0.05)
