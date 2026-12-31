"""Makes the directories and the file "u", and pins them: /d to rank 1 and /d/C to rank 0.

Argument: filesystem.
"""
import os
import sys

import cephfs

client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
client.conf_set("client_mount_timeout", "60")
client.mount(filesystem_name=sys.argv[1].encode())
for directory in ("/d", "/d/A", "/d/B", "/d/C"):
    client.mkdir(directory, 0o755)
file = client.open("/d/C/u", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
client.write(file, b"u", 0)
client.close(file)
client.setxattr("/d/C", "ceph.dir.pin", b"0", 0)
client.setxattr("/d", "ceph.dir.pin", b"1", 0)
client.unmount()
client.shutdown()
