"""Lists a snapshot through one handle and looks up other files in between.

Arguments: filesystem, directory, name of its snapshot, directory with the other files,
prefix of their names, client_cache_size (0 keeps the default), number of names to read
before the lookups, number of lookups, seconds to wait after them. Prints the names of the
snapshot and of the live directory, and what the log of the client says about its readdir
requests for the handle and about its cache entry of the snapshot.
"""
import datetime
import json
import os
import sys
import time

import cephfs

filesystem, directory, snapshot, others, prefix = sys.argv[1:6]
cache_size, first, lookups = map(int, sys.argv[6:9])
wait = float(sys.argv[9])
log = "/tmp/list-snapshot-%d.log" % os.getpid()


def read(handle, limit=None):
    names = []
    while limit is None or len(names) < limit:
        entry = fs.readdir(handle)
        if entry is None:
            break
        if entry.d_name not in (b".", b".."):
            names.append(entry.d_name.decode())
    return names


fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
for name, value in (("client_mount_timeout", "30"), ("log_file", log), ("log_to_file", "true"),
                    ("log_to_stderr", "false"), ("err_to_stderr", "false"), ("debug_client", "15")):
    fs.conf_set(name, value)
if cache_size:
    fs.conf_set("client_cache_size", str(cache_size))
fs.mount(filesystem_name=filesystem.encode())
result = {"cache_size": int(fs.conf_get("client_cache_size"))}

# 1. The client opens the snapshot and reads the first names.
handle = fs.opendir("%s/.snap/%s" % (directory, snapshot))
names = read(handle, first)
result["first"] = len(names)
first_read = time.time()

# 2. It looks up the other files and waits.
for i in range(lookups):
    fs.stat("%s/%s%04d" % (others, prefix, i))
result["lookups"] = lookups
time.sleep(wait)
read_on = time.time()

# 3. It reads the other names through the same handle.
names += read(handle)
all_read = time.time()
fs.closedir(handle)
result["names"] = names

# 4. It lists the live directory. The log has milliseconds, and the pause tells the requests
# of both listings apart.
time.sleep(0.5)
handle = fs.opendir(directory)
result["live"] = read(handle)
fs.closedir(handle)
fs.unmount()
fs.shutdown()

result.update(requests=0, outside_snapshot=0, dropped=False, evidence=[])
with open(log, errors="replace") as lines:
    for line in lines:
        request = "send_request client_request(" in line and " readdir #" in line
        if not request and "trim_dentry unlinking dn %s in dir" % snapshot not in line:
            continue
        at = datetime.datetime.strptime(line.split(" ", 1)[0], "%Y-%m-%dT%H:%M:%S.%f%z").timestamp()
        if request and at <= all_read:
            result["requests"] += 1
            if "//" + snapshot + " " not in line:
                result["outside_snapshot"] += 1
                if result["outside_snapshot"] <= 2:
                    result["evidence"].append(line.strip()[:240])
        elif not request and first_read <= at <= read_on:
            result["dropped"] = True
            result["evidence"].append(line.strip()[:240])
os.unlink(log)
print(json.dumps(result))
