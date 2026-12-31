# Opens argv[2] idle connections to the port argv[1] of this container and closes them
# after five seconds. Prints how many file descriptors radosgw has open just before that
# and five seconds after it.
import glob
import json
import os
import socket
import sys
import time

port, count = int(sys.argv[1]), int(sys.argv[2])

for path in glob.glob("/proc/[0-9]*/comm"):
    with open(path) as file:
        if file.read().strip() == "radosgw":
            gateway = int(path.split("/")[2])
            break
else:
    sys.exit("radosgw does not run")


def descriptors():
    return len(os.listdir("/proc/%d/fd" % gateway))


idle = [socket.create_connection(("127.0.0.1", port), timeout=10) for _ in range(count)]
time.sleep(5)
during = descriptors()
for connection in idle:
    connection.close()
time.sleep(5)
print(json.dumps({"during": during, "after": descriptors()}))
