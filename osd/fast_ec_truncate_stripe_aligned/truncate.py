# Writes 16 KiB to the object argv[2] of the pool argv[1], truncates it to
# argv[3] bytes and reads it.
import json
import sys

import rados

pool, name, size = sys.argv[1], sys.argv[2], int(sys.argv[3])
cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
# The client sends an operation again to the next primary OSD. This ends the wait
# for an answer when none is left.
cluster.conf_set("rados_osd_op_timeout", "45")
cluster.connect()
ioctx = cluster.open_ioctx(pool)
data = bytes(i % 251 for i in range(16384))
ioctx.write_full(name, data)
result = {"answered": True, "size": 0, "prefix": False}
try:
    ioctx.trunc(name, size)
    read = ioctx.read(name, len(data))
    result.update(size=len(read), prefix=read == data[: len(read)])
except rados.TimedOut:
    result["answered"] = False
print(json.dumps(result))
