"""Counts the entries that "radosgw-admin bi list" prints for a bucket.

Arguments: bucket, number of entries and of seconds after which the program stops the
command, because a listing that starts over does not end. Prints all entries, how many of them
differ and whether the command came to its end.

Umbrella prints only 1000 entries without --max-entries. In the other versions it
is the size of a page, which the OSD limits to 1000 entries in all of them.
"""
import json
import subprocess
import sys
import threading

bucket, limit, timeout = sys.argv[1], int(sys.argv[2]), float(sys.argv[3])
process = subprocess.Popen(
    ["radosgw-admin", "bi", "list", "--bucket", bucket, "--max-entries", str(limit + 1)], stdout=subprocess.PIPE)
timer = threading.Timer(timeout, process.kill)
timer.start()
entries, distinct = 0, set()
for line in process.stdout:
    if line.strip().startswith(b'"idx":'):
        entries += 1
        distinct.add(line)
        if entries >= limit:
            process.kill()
            break
code = process.wait()
timer.cancel()
print(json.dumps({"entries": entries, "distinct": len(distinct), "ended": code == 0}))
