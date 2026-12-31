"""Flattens a clone with its LUKS2 encryption and that of its parent loaded.

Arguments: pool/image, passphrases of the image and then of its parent. Without the loaded
encryption, a flatten copies data that the passphrase of the clone cannot decrypt.
"""
import sys

import rados
import rbd

pool, name = sys.argv[1].split("/")
# librbd reads the passphrases from this list, so it must live as long as the call.
keys = [(rbd.RBD_ENCRYPTION_FORMAT_LUKS2, key.encode()) for key in sys.argv[2:]]
conf = {"rados_mon_op_timeout": "10", "rados_osd_op_timeout": "15", "rbd_cache": "false"}
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf=conf) as cluster, cluster.open_ioctx(pool) as ioctx:
    with rbd.Image(ioctx, name) as image:
        image.encryption_load2(keys)
        image.flatten()
