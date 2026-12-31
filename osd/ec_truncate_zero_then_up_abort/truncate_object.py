"""Truncates an object with one or more write operations.

Arguments: pool, object, and for each operation its sizes in their order, such as 0,4096.
Prints whether all operations got an answer.
"""
import json
import sys

import rados

pool, name, *operations = sys.argv[1:]
cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
# The client sends an operation again to the next primary OSD. This ends the wait
# for an answer when none is left.
cluster.conf_set("rados_osd_op_timeout", "45")
cluster.connect()
ioctx = cluster.open_ioctx(pool)
answered = True
try:
    for sizes in operations:
        with rados.WriteOpCtx() as op:
            for size in sizes.split(","):
                op.truncate(int(size))
            ioctx.operate_write_op(op, name)
except rados.TimedOut:
    answered = False
print(json.dumps(answered))
