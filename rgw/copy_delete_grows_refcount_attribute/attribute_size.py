"""Prints the size of the attribute refcount of object argv[2] in pool argv[1], or -1 without it."""
import sys

import rados

cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.connect()
pool = cluster.open_ioctx(sys.argv[1])
print(dict((name, len(value)) for name, value in pool.get_xattrs(sys.argv[2])).get("refcount", -1))
pool.close()
cluster.shutdown()
