"""Zeroes ranges of objects in the pool argv[1] with WriteOp.zero.

Each further argument is a range offset:length. Prints for each one the ranges of
zeros that a new object of 64 KiB has before and after the call.
"""
import itertools
import json
import sys

import rados

SIZE = 65536


def zeros(ioctx, name):
    data = ioctx.read(name, SIZE + 1)
    assert len(data) == SIZE and set(data) <= {0, 0xAA}, "unexpected data"
    ranges, start = [], 0
    for value, run in itertools.groupby(data):
        length = len(list(run))
        if value == 0:
            ranges.append([start, length])
        start += length
    return ranges


cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.connect()
ioctx = cluster.open_ioctx(sys.argv[1])
results = []
for name in sys.argv[2:]:
    offset, length = map(int, name.split(":"))
    ioctx.write_full(name, b"\xaa" * SIZE)
    before = zeros(ioctx, name)
    with rados.WriteOpCtx() as op:
        op.zero(offset, length)
        ioctx.operate_write_op(op, name)
    results.append({"before": before, "after": zeros(ioctx, name)})
print(json.dumps(results))
