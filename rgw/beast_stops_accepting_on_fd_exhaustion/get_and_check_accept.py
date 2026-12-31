# Sends a GET to the port argv[1] of this container and waits argv[2] seconds for the
# answer. Prints its status, or the error. After a timeout it also prints whether the
# gateway has accepted the connection.
import http.client
import json
import socket
import sys

port, timeout = int(sys.argv[1]), int(sys.argv[2])


def port_of(address):
    return int(address.split(":")[1], 16)


def accepted(client):
    """Tells whether the gateway has accepted the connection from the port client."""
    with open("/proc/net/tcp") as file:
        connections = [line.split() for line in list(file)[1:]]
    for fields in connections:
        if port_of(fields[1]) == port and port_of(fields[2]) == client:
            # The kernel gives a connection its inode when a process accepts it.
            return fields[9] != "0"
    return None


def get():
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=timeout)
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


print(json.dumps(get()))
