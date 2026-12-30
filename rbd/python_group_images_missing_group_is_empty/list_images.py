# Prints the number of images of a group, or that the group is missing.
import sys

import rados
import rbd

pool, group = sys.argv[1:]
with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster, cluster.open_ioctx(pool) as io:
    try:
        print(len(list(rbd.Group(io, group).list_images())), "images")
    except rbd.ObjectNotFound:
        print("missing")
