"""Prints how many files of make_files.py have their data.

Arguments: filesystem, path of the first directory, number of the others.
"""
import os
import sys

import cephfs

filesystem, root, count = sys.argv[1], sys.argv[2], int(sys.argv[3])

client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
client.conf_set("client_mount_timeout", "60")
client.mount(filesystem_name=filesystem.encode())
intact = 0
for i in range(count):
    directory = "%s/%d" % (root, i)
    file = client.open(directory + "/file", os.O_RDONLY)
    intact += client.read(file, 0, 100) == directory.encode()
    client.close(file)
client.unmount()
client.shutdown()
print(intact)
