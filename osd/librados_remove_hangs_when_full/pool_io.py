# Writes or removes the objects argv[3:] of the pool argv[1], as argv[2] says,
# and stops at the first one without an answer in 20 seconds. Prints how the last
# operation ended and whether its object exists.
import json
import sys

import rados

pool, action, names = sys.argv[1], sys.argv[2], sys.argv[3:]
cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rados_osd_op_timeout", "20")
cluster.connect()
ioctx = cluster.open_ioctx(pool)
result = "done"
for name in names:
    try:
        if action == "write":
            ioctx.write_full(name, b"x")
        else:
            ioctx.remove_object(name)
    except rados.TimedOut:
        result = "timeout"
        break
try:
    ioctx.stat(name)
    exists = True
except rados.ObjectNotFound:
    exists = False
print(json.dumps({"result": result, "exists": exists}))
