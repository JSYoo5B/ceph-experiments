# Writes data at the start of an encrypted image.
import sys

import rados
import rbd

pool, image, passphrase, data = sys.argv[1:]
with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster, cluster.open_ioctx(pool) as io:
    with rbd.Image(io, image) as opened:
        opened.encryption_load(rbd.RBD_ENCRYPTION_FORMAT_LUKS2, passphrase.encode())
        opened.write(data.encode(), 0)
