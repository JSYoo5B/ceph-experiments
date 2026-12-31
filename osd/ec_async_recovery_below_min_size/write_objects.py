"""Writes argv[3] objects to the pool argv[1] whose names begin with argv[2].

Prints whether all writes got an answer, each within 30 seconds.
"""
import json
import sys

import rados

cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rados_osd_op_timeout", "30")
cluster.connect()
ioctx = cluster.open_ioctx(sys.argv[1])
answered = True
try:
    for i in range(int(sys.argv[3])):
        ioctx.write_full("%s-%d" % (sys.argv[2], i), b"x" * 8192)
except rados.TimedOut:
    answered = False
print(json.dumps(answered))
