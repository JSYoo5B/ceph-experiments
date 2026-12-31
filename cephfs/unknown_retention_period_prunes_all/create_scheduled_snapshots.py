"""Creates a directory with snapshots that have the names of scheduled ones, one for each
minute from 2020-01-01 00:00 UTC, and another snapshot with the name "manual".

Arguments: filesystem, directory, number of scheduled snapshots.
"""
import datetime
import sys

import cephfs

name, directory, count = sys.argv[1], sys.argv[2], int(sys.argv[3])
fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout", "30")
fs.mount(filesystem_name=name.encode())
fs.mkdir(directory, 0o755)
start = datetime.datetime(2020, 1, 1)
for i in range(count):
    time = start + datetime.timedelta(minutes=i)
    fs.mkdir(directory + "/.snap/scheduled-" + time.strftime("%Y-%m-%d-%H_%M_%S_UTC"), 0o755)
fs.mkdir(directory + "/.snap/manual", 0o755)
fs.unmount()
fs.shutdown()
