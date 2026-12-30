# Writes 8 KiB to the object argv[2] of the pool argv[1] and truncates it to 0
# and then to 4 KiB, in one operation if argv[3] is "together".
import json
import sys

import rados

pool, name, how = sys.argv[1:]
cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
# The client sends an operation again to the next primary OSD. This ends the wait
# for an answer when none is left.
cluster.conf_set("rados_osd_op_timeout", "45")
cluster.connect()
ioctx = cluster.open_ioctx(pool)
ioctx.write_full(name, b"x" * 8192)


def truncate(*sizes):
    with rados.WriteOpCtx() as op:
        for size in sizes:
            op.truncate(size)
        ioctx.operate_write_op(op, name)


result = {"answered": True, "size": 0, "zeros": False}
try:
    if how == "together":
        truncate(0, 4096)
    else:
        truncate(0)
        truncate(4096)
    data = ioctx.read(name, 8192)
    result.update(size=len(data), zeros=not any(data))
except rados.TimedOut:
    result["answered"] = False
print(json.dumps(result))
