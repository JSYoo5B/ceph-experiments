# Writes the sources and the targets of the copies to the pool argv[1]. Each target has 50
# omap keys.
import sys

import rados


def write(name, keys):
    with rados.WriteOpCtx() as op:
        op.write_full(name.encode())
        if keys:
            pool.set_omap(op, tuple(keys), tuple(b"value" for _ in keys))
        pool.operate_write_op(op, name)


with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster, cluster.open_ioctx(sys.argv[1]) as pool:
    write("source", [])
    write("source-omap", ["new"])
    for target in "target-up", "target-omap", "target":
        write(target, ["old-%02d" % i for i in range(50)])
