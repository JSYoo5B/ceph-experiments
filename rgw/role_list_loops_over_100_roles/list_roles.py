# Runs "radosgw-admin role list" and counts the roles that it prints. A listing
# that does not end is stopped after argv[1] roles or argv[2] seconds.
import json
import re
import subprocess
import sys
import threading

limit, timeout = int(sys.argv[1]), float(sys.argv[2])
process = subprocess.Popen(["radosgw-admin", "role", "list"], stdout=subprocess.PIPE,
                           stderr=subprocess.DEVNULL, text=True)
timer = threading.Timer(timeout, process.kill)
timer.start()
names = []
tail = ""
while len(names) < limit:
    # The document has no line breaks, so it is read in blocks.
    block = process.stdout.read(4096)
    if not block:
        break
    tail += block
    end = 0
    for match in re.finditer(r'"RoleName":\s*"([^"]+)"', tail):
        names.append(match[1])
        end = match.end()
    tail = tail[end:]
stopped = len(names) >= limit
if stopped:
    process.kill()
code = process.wait()
timer.cancel()
print(json.dumps({
    "ended": not stopped and code >= 0,
    "code": code,
    "printed": len(names),
    "distinct": len(set(names)),
}))
