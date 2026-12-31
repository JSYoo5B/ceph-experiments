"""Removes an object with rados_remove, the default remove call of librados.

Arguments: pool, object. Prints whether the removal got an answer in 20 seconds.
"""
import json
import sys

import rados

cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rados_osd_op_timeout", "20")
cluster.connect()
ioctx = cluster.open_ioctx(sys.argv[1])
try:
    ioctx.remove_object(sys.argv[2])
    answered = True
except rados.TimedOut:
    answered = False
print(json.dumps(answered))
