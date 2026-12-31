"""Writes a file to the start of an image with its LUKS2 encryption loaded.

Arguments: pool/image, file, passphrases of the image and then of its parent.
"""
import sys

import rados
import rbd

(pool, name), path = sys.argv[1].split("/"), sys.argv[2]
# librbd reads the passphrases from this list, so it must live as long as the call.
keys = [(rbd.RBD_ENCRYPTION_FORMAT_LUKS2, key.encode()) for key in sys.argv[3:]]
with open(path, "rb") as file:
    data = file.read()
conf = {"rados_mon_op_timeout": "10", "rados_osd_op_timeout": "15", "rbd_cache": "false"}
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf=conf) as cluster, cluster.open_ioctx(pool) as ioctx:
    with rbd.Image(ioctx, name) as image:
        if len(keys) == 1:
            image.encryption_load(*keys[0])
        else:
            image.encryption_load2(keys)
        assert image.write(data, 0) == len(data)
        image.flush()
