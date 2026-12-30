"""Creates argv[3] snapshots of the new directory argv[2] in filesystem argv[1].

They have the names of scheduled snapshots, one for each minute from 2020-01-01 00:00 UTC.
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
fs.unmount()
fs.shutdown()
