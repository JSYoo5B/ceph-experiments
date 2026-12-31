"""Reads the start of an image with its LUKS1 encryption loaded.

Arguments: pool/image, passphrase, length. Prints the data in base64.
"""
import base64
import sys

import rados
import rbd

(pool, name), passphrase = sys.argv[1].split("/"), sys.argv[2].encode()
cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rbd_cache", "false")
cluster.connect()
ioctx = cluster.open_ioctx(pool)
with rbd.Image(ioctx, name) as image:
    image.encryption_load(rbd.RBD_ENCRYPTION_FORMAT_LUKS1, passphrase)
    data = image.read(0, int(sys.argv[3]))
print(base64.b64encode(data).decode())
