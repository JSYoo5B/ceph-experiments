"""Writes an object of 16 KiB with the byte "a". Then it writes 4 KiB with the byte "b" at
8 KiB and truncates the object to 16000 bytes. Prints the object as runs of equal bytes, in
JSON: pairs of the byte and the length.

Arguments: pool, object, number of operations for the write and the truncate (1 or 2).
"""
import itertools
import json
import sys

import rados

pool, name, operations = sys.argv[1:]

with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster:
    with cluster.open_ioctx(pool) as ioctx:
        ioctx.write_full(name, b"a" * 16384)
        if operations == "1":
            with rados.WriteOpCtx() as operation:
                operation.write(b"b" * 4096, 8192)
                operation.truncate(16000)
                ioctx.operate_write_op(operation, name)
        else:
            ioctx.write(name, b"b" * 4096, 8192)
            ioctx.trunc(name, 16000)
        content = ioctx.read(name, 20000)
print(json.dumps([[byte, len(list(run))] for byte, run in itertools.groupby(content)]))
