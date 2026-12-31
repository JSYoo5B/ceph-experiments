# Purges the trash of a pool up to a cutoff, which it gets in seconds since the epoch and gives to
# librbd as a datetime in UTC. Prints the time for the same fields read as local time.
import datetime
import sys
import time

import rados
import rbd

pool, seconds = sys.argv[1:]
cutoff = datetime.datetime.fromtimestamp(int(seconds), datetime.timezone.utc)
conf = {"rados_osd_op_timeout": "30", "rados_mon_op_timeout": "30"}
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf=conf) as cluster, cluster.open_ioctx(pool) as io:
    rbd.RBD().trash_purge(io, cutoff)
print(int(time.mktime(cutoff.timetuple())))
