"""Finds a RADOS object with this size and SHA-256 in a pool and prints its name. It is an
error if there is none.

Arguments: pool, size, SHA-256. The content must fit into one RADOS object of RGW, 4 MiB.
"""
import hashlib
import sys

import rados

pool, size, digest = sys.argv[1], int(sys.argv[2]), sys.argv[3]
timeouts = {"rados_mon_op_timeout": "15", "rados_osd_op_timeout": "15"}
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf=timeouts) as cluster:
    with cluster.open_ioctx(pool) as io:
        for obj in io.list_objects():
            if obj.stat()[0] == size and hashlib.sha256(obj.read(size)).hexdigest() == digest:
                print(obj.key)
                break
        else:
            sys.exit("no object in %s has the content" % pool)
