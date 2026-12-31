"""Makes a directory with other directories in it, each with the file "file" that has the
path of its directory as its data.

Arguments: filesystem, path of the first directory, number of the others.
"""
import os
import sys

import cephfs

filesystem, root, count = sys.argv[1], sys.argv[2], int(sys.argv[3])

client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
client.conf_set("client_mount_timeout", "60")
client.mount(filesystem_name=filesystem.encode())
client.mkdir(root, 0o755)
for i in range(count):
    directory = "%s/%d" % (root, i)
    client.mkdir(directory, 0o755)
    file = client.open(directory + "/file", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
    client.write(file, directory.encode(), 0)
    client.close(file)
client.unmount()
client.shutdown()
