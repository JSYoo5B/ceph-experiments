"""Makes the files "f" and "t" in /d/A, and in /d/B a second name for "f" and for "u".

Argument: filesystem.
"""
import os
import sys

import cephfs

client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
client.conf_set("client_mount_timeout", "60")
client.mount(filesystem_name=sys.argv[1].encode())
for name in ("f", "t"):
    file = client.open("/d/A/" + name, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
    client.write(file, name.encode(), 0)
    client.close(file)
client.link(b"/d/A/f", b"/d/B/f-link")
client.link(b"/d/C/u", b"/d/B/u-link")
client.unmount()
client.shutdown()
