"""Mounts the root of a CephFS filesystem with mount(2). Prints the errno. mount.ceph would try
to load the kernel module. The key and the addresses of the monitors come from the files of the
client and are never printed.

Arguments: client, filesystem, mount point.
"""
import base64
import ctypes
import json
import os
import re
import sys

user, filesystem, target = sys.argv[1:]
with open("/etc/ceph/ceph.conf") as conf:
    hosts = re.search(r"^\s*mon[ _]host\s*=\s*(.+)$", conf.read(), re.M).group(1)
addresses = re.findall(r"v2:([0-9.]+:[0-9]+)", hosts)
if not addresses:
    sys.exit("no IPv4 Messenger v2 MON address in mon_host")
with open("/etc/ceph/ceph.client.%s.keyring" % user) as keyring:
    secret = re.search(r"key\s*=\s*(\S+)", keyring.read()).group(1)
# A decoded Cephx key starts with its type, little-endian. 1 is AES.
key_type = int.from_bytes(base64.b64decode(secret)[:2], "little")
if key_type != 1:
    sys.exit("the client has a Cephx key of type %d, but the kernel decodes only AES keys (1)" % key_type)
options = "name=%s,secret=%s,mds_namespace=%s,ms_mode=prefer-crc" % (user, secret, filesystem)
os.makedirs(target, exist_ok=True)
libc = ctypes.CDLL("libc.so.6", use_errno=True)
failed = libc.mount((",".join(addresses) + ":/").encode(), target.encode(), b"ceph", 0, options.encode())
print(json.dumps({"errno": ctypes.get_errno() if failed else 0}))
