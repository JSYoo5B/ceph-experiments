"""Counts the entries that "radosgw-admin bi list" prints for the bucket argv[1].

It stops the command after argv[2] entries or 120 seconds, because a listing that
starts over does not end. The result is a JSON object.
"""
import json
import subprocess
import sys
import threading

process = subprocess.Popen(["radosgw-admin", "bi", "list", "--bucket", sys.argv[1]], stdout=subprocess.PIPE)
timer = threading.Timer(120, process.kill)
timer.start()
entries, distinct, ended = 0, set(), True
for line in process.stdout:
    if line.strip().startswith(b'"idx":'):
        entries += 1
        distinct.add(line)
        if entries >= int(sys.argv[2]):
            process.kill()
            break
code = process.wait()
timer.cancel()
print(json.dumps({"entries": entries, "distinct": len(distinct), "ended": code == 0}))
