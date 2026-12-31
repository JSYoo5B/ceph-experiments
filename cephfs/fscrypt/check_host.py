"""Reads what this container may use for a mount of CephFS. Prints a JSON object with the
kernel, the registered filesystem types, ceph-fuse, /dev/fuse, CAP_SYS_ADMIN and the security
label. It loads and mounts nothing.
"""
import json
import os
import sys

with open("/proc/self/uid_map") as mapping:
    if mapping.read().split()[:2] != ["0", "0"]:
        sys.exit("CephFS mounts require a rootful Linux engine without UID remapping")
result = {"kernel": os.uname().release, "machine": os.uname().machine, "ceph_fuse": os.access("/usr/bin/ceph-fuse", os.X_OK)}
with open("/proc/filesystems") as filesystems:
    types = [line.split()[-1] for line in filesystems if line.strip()]
result["kernel_ceph"], result["kernel_fuse"] = "ceph" in types, "fuse" in types
with open("/proc/self/status") as status:
    effective = [line.split()[1] for line in status if line.startswith("CapEff:")][0]
result["cap_sys_admin"] = bool(int(effective, 16) >> 21 & 1)
try:
    with open("/proc/self/attr/current") as label:
        result["label"] = label.read().strip("\x00\n ")
except OSError as error:
    result["label"] = "unreadable: %s" % os.strerror(error.errno)
try:
    os.close(os.open("/dev/fuse", os.O_RDWR))
except OSError as error:
    result["device_errno"] = error.errno
print(json.dumps(result))
