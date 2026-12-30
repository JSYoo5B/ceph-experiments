# Lists the snapshots of a group several times and prints how often this worked and how often the
# group was missing.
import gc
import json
import sys

import rados
import rbd

pool, group, rounds = sys.argv[1], sys.argv[2], int(sys.argv[3])
result = {"Empty": 0, "Missing": 0}
with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster, cluster.open_ioctx(pool) as io:
    for _ in range(rounds):
        try:
            result["Empty"] += not list(rbd.Group(io, group).list_snaps())
        except rbd.ObjectNotFound:
            result["Missing"] += 1
        gc.collect()
print(json.dumps(result))
