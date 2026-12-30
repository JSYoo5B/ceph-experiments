# Writes one object to the pool argv[1] and prints whether an answer came in 20
# seconds.
import json
import sys

import rados

cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rados_osd_op_timeout", "20")
cluster.connect()
ioctx = cluster.open_ioctx(sys.argv[1])
try:
    ioctx.write_full("object", b"x")
    answered = True
except rados.TimedOut:
    answered = False
print(json.dumps(answered))
