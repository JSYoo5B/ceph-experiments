# Prints the images in the trash of a pool with the end of their protection in seconds since the
# epoch.
import calendar
import json
import sys

import rados
import rbd


def epoch(end):
    # A datetime without a timezone is in UTC.
    return int(end.timestamp()) if end.tzinfo else calendar.timegm(end.timetuple())


conf = {"rados_osd_op_timeout": "30", "rados_mon_op_timeout": "30"}
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf=conf) as cluster, cluster.open_ioctx(sys.argv[1]) as io:
    print(json.dumps([
        {"id": image["id"], "name": image["name"], "deadline": epoch(image["deferment_end_time"])}
        for image in rbd.RBD().trash_list(io)
    ]))
