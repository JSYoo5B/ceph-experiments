"""Sends the record of a group snapshot to the OSD, as librbd does in the last step of the
creation. No command of the rbd CLI does this step alone.

Arguments: pool, header object of the group, record in hexadecimal digits. Prints 0 if the
OSD accepts the record, and its negative error number otherwise.
"""
import sys

import rados

pool, header, record = sys.argv[1], sys.argv[2], bytes.fromhex(sys.argv[3])
timeouts = {"rados_osd_op_timeout": "30", "rados_mon_op_timeout": "30"}
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf=timeouts) as cluster:
    with cluster.open_ioctx(pool) as io:
        try:
            status, _ = io.execute(header, "rbd", "group_snap_set", record)
        except rados.Error as error:
            if not error.errno:
                raise
            status = -abs(error.errno)
print(status)
