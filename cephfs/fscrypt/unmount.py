"""Unmounts a mount point with umount2. Prints the errno and the mounts that are left there, as
mount point and filesystem type.

Arguments: mount point, flags of umount2 (2 is MNT_DETACH).
"""
import ctypes
import json
import sys

target, flags = sys.argv[1], int(sys.argv[2])
libc = ctypes.CDLL("libc.so.6", use_errno=True)
failed = libc.umount2(target.encode(), flags)
errno = ctypes.get_errno() if failed else 0
with open("/proc/mounts") as mounts:
    left = [line.split()[1:3] for line in mounts if line.split()[1].startswith(target)]
print(json.dumps({"errno": errno, "mounts": left}))
