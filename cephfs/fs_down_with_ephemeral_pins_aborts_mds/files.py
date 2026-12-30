# Uses the filesystem argv[1] as argv[2] says. "create" makes 16 directories below
# /tree with a file each. "pin" distributes them over the active MDS ranks. "read"
# reads all files. Prints the number of directories with the expected data.
import os
import sys

import cephfs

filesystem, action = sys.argv[1:]
directories = [b"/tree/%d" % i for i in range(16)]

client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
client.conf_set("client_mount_timeout", "60")
client.mount(filesystem_name=filesystem.encode())
if action == "create":
    client.mkdir(b"/tree", 0o755)
    for directory in directories:
        client.mkdir(directory, 0o755)
        file = client.open(directory + b"/file", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
        client.write(file, directory, 0)
        client.close(file)
elif action == "pin":
    client.setxattr(b"/tree", b"ceph.dir.pin.distributed", b"1", 0)
found = 0
for directory in directories:
    file = client.open(directory + b"/file", os.O_RDONLY)
    found += client.read(file, 0, 100) == directory
    client.close(file)
client.unmount()
client.shutdown()
print(found)
