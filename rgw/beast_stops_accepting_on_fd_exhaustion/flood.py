# Runs in the container of the gateway. Lowers the number of file descriptors that
# radosgw may have to argv[1] more than it has, opens argv[2] idle connections to
# its port and closes them after five seconds. Sends a GET before and after this,
# with 30 seconds for the answer. Prints the results of both and the numbers of
# descriptors.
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


def connections():
    """Returns the fields of all IPv4 connections."""
    with open("/proc/net/tcp") as file:
        return [line.split() for line in list(file)[1:]]


def port_of(address):
    return int(address.split(":")[1], 16)


def find_port():
    """Returns the port on which radosgw listens for IPv4 connections."""
    sockets = set()
    for name in os.listdir("/proc/%d/fd" % gateway):
        try:
            sockets.add(os.readlink("/proc/%d/fd/%s" % (gateway, name)))
        except FileNotFoundError:
            pass
    for fields in connections():
        # State 0A is a listening socket.
        if fields[3] == "0A" and "socket:[%s]" % fields[9] in sockets:
            return port_of(fields[1])
    sys.exit("radosgw does not listen")


def accepted(client):
    """Reports whether radosgw has accepted the connection from the port client."""
    for fields in connections():
        if port_of(fields[1]) == port and port_of(fields[2]) == client:
            # The kernel gives a connection its inode when a process accepts it.
            return fields[9] != "0"
    return None


def get():
    """Returns the status of a GET, or the error and whether the gateway had accepted
    the connection by then."""
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=30)
    try:
        connection.connect()
        client = connection.sock.getsockname()[1]
        try:
            connection.request("GET", "/")
            return {"status": connection.getresponse().status}
        except socket.timeout:
            return {"error": "timeout", "accepted": accepted(client)}
    except (OSError, http.client.HTTPException) as error:
        return {"error": repr(error)}
    finally:
        connection.close()


gateway = find_gateway()
port = find_port()
out = {"before": get(), "idle": descriptors()}
out["limit"] = out["idle"] + spare
hard = resource.prlimit(gateway, resource.RLIMIT_NOFILE)[1]
resource.prlimit(gateway, resource.RLIMIT_NOFILE, (out["limit"], hard))

idle = [socket.create_connection(("127.0.0.1", port), timeout=10) for _ in range(count)]
time.sleep(5)
out["flood"] = descriptors()
for connection in idle:
    connection.close()
time.sleep(5)
out["closed"] = descriptors()
out["after"] = get()
print(json.dumps(out))
