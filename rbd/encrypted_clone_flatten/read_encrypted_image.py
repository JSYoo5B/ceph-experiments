"""Reads a part of an image with its LUKS2 encryption loaded, or the encrypted data.

Arguments: pool/image, offset, length, passphrases of the image and then of its parent.
Without a passphrase it reads the encrypted data. Prints whether librbd refused the
passphrases with EPERM, the size of the image and the data in base64.
"""
import base64
import errno
import json
import sys

import rados
import rbd

pool, name = sys.argv[1].split("/")
offset, length = int(sys.argv[2]), int(sys.argv[3])
# librbd reads the passphrases from this list, so it must live as long as the call.
keys = [(rbd.RBD_ENCRYPTION_FORMAT_LUKS2, key.encode()) for key in sys.argv[4:]]
conf = {"rados_mon_op_timeout": "10", "rados_osd_op_timeout": "15", "rbd_cache": "false"}
result = {"refused": False}
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf=conf) as cluster, cluster.open_ioctx(pool) as ioctx:
    with rbd.Image(ioctx, name) as image:
        try:
            if len(keys) == 1:
                image.encryption_load(*keys[0])
            elif keys:
                image.encryption_load2(keys)
        except rbd.PermissionError as error:
            # An invalid header, a timeout or an I/O error is not a refused passphrase.
            if error.errno != errno.EPERM:
                raise
            result["refused"] = True
        else:
            data = image.read(offset, length) if length else b""
            result.update(size=image.size(), data=base64.b64encode(data).decode())
print(json.dumps(result))
