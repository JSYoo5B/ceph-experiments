"""Zeroes a range of an object with WriteOp.zero.

Arguments: pool, object, offset, length.
"""
import sys

import rados

pool, name, offset, length = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4])
with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster, cluster.open_ioctx(pool) as ioctx:
    with rados.WriteOpCtx() as op:
        op.zero(offset, length)
        ioctx.operate_write_op(op, name)
