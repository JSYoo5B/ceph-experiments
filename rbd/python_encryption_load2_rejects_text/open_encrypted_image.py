# Loads the encryption of an image with encryption_load or encryption_load2, with the passphrases
# as text or as bytes. Prints "refused", or whether the image then has the expected data.
import sys

import rados
import rbd

pool, name, data, function, passed_as = sys.argv[1:6]
passphrases = [p if passed_as == "text" else p.encode() for p in sys.argv[6:]]
LUKS2 = rbd.RBD_ENCRYPTION_FORMAT_LUKS2

with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster, cluster.open_ioctx(pool) as io:
    with rbd.Image(io, name) as image:
        try:
            if function == "encryption_load":
                image.encryption_load(LUKS2, passphrases[0])
            else:
                image.encryption_load2([(LUKS2, p) for p in passphrases])
        except rbd.PermissionError:
            print("refused")
        else:
            print("opened" if image.read(0, len(data)) == data.encode() else "wrong data")
