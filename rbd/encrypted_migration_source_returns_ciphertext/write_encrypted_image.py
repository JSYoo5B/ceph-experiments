"""Writes a file to the start of an image with its LUKS1 encryption loaded.

Arguments: pool/image, passphrase, file.
"""
import sys

import rados
import rbd

(pool, name), passphrase = sys.argv[1].split("/"), sys.argv[2].encode()
with open(sys.argv[3], "rb") as file:
    data = file.read()
cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rbd_cache", "false")
cluster.connect()
ioctx = cluster.open_ioctx(pool)
with rbd.Image(ioctx, name) as image:
    image.encryption_load(rbd.RBD_ENCRYPTION_FORMAT_LUKS1, passphrase)
    image.write(data, 0)
    image.flush()
