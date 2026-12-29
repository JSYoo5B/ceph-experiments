# Runs in the container of the gateway. Lowers the number of file descriptors that
# radosgw may have to argv[1] more than it has, opens argv[2] idle connections to
# its port and closes them after five seconds. Sends a GET before and after this,
# with 30 seconds for the answer. Prints the statuses, 0 without an answer, and
# the numbers of descriptors.
import glob
import http.client
import json
import os
import resource
import socket
import sys
import time

spare, count = int(sys.argv[1]), int(sys.argv[2])


def find_gateway():
    for path in glob.glob("/proc/[0-9]*/comm"):
        with open(path) as file:
            if file.read().strip() == "radosgw":
                return int(path.split("/")[2])
    sys.exit("radosgw does not run")


def descriptors():
    return len(os.listdir("/proc/%d/fd" % gateway))


def find_port():
    """Returns the port on which radosgw listens for IPv4 connections."""
    sockets = set()
    for name in os.listdir("/proc/%d/fd" % gateway):
        try:
            sockets.add(os.readlink("/proc/%d/fd/%s" % (gateway, name)))
        except FileNotFoundError:
            pass
    with open("/proc/net/tcp") as file:
        for fields in map(str.split, list(file)[1:]):
            # State 0A is a listening socket.
            if fields[3] == "0A" and "socket:[%s]" % fields[9] in sockets:
                return int(fields[1].split(":")[1], 16)
    sys.exit("radosgw does not listen")


def get():
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=30)
    try:
        connection.request("GET", "/")
        return connection.getresponse().status
    except (OSError, http.client.HTTPException) as error:
        print("GET: %r" % error, file=sys.stderr)
        return 0
    finally:
        connection.close()


gateway = find_gateway()
port = find_port()
out = {"before": get(), "idle": descriptors()}
out["limit"] = out["idle"] + spare
# A process without privileges may set the limits of another one of its user.
user = os.stat("/proc/%d" % gateway).st_uid
hard = resource.prlimit(gateway, resource.RLIMIT_NOFILE)[1]
child = os.fork()
if child == 0:
    os.setresuid(user, user, user)
    resource.prlimit(gateway, resource.RLIMIT_NOFILE, (out["limit"], hard))
    os._exit(0)
if os.waitpid(child, 0)[1] != 0:
    sys.exit("the limit was not set")

connections = [socket.create_connection(("127.0.0.1", port), timeout=10) for _ in range(count)]
time.sleep(5)
out["flood"] = descriptors()
for connection in connections:
    connection.close()
time.sleep(5)
out["closed"] = descriptors()
out["after"] = get()
print(json.dumps(out))
