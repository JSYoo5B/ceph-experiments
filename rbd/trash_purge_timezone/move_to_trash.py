# Moves images to the trash. The arguments are the pool, and for each image its name and the
# seconds for which it is protected from a purge.
import sys

import rados
import rbd

pool, images = sys.argv[1], sys.argv[2:]
conf = {"rados_osd_op_timeout": "30", "rados_mon_op_timeout": "30"}
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf=conf) as cluster, cluster.open_ioctx(pool) as io:
    for name, delay in zip(images[::2], images[1::2]):
        rbd.RBD().trash_move(io, name, int(delay))
