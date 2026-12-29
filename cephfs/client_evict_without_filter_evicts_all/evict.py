# Mounts the filesystem argv[1] with three libcephfs clients, each with an open
# file. Evicts the third one by its ID and then sends the eviction command without
# a filter. Prints the exit code and the output of both commands and, after each,
# what the clients show: whether the MDS has their session, whether their address
# is on the blocklist, and whether they can still create a file.
import json
import os
import subprocess
import sys
import threading

import cephfs

filesystem = sys.argv[1]


def ceph(*args):
    done = subprocess.run(("timeout", "60", "ceph") + args, stdout=subprocess.PIPE, stderr=subprocess.PIPE, universal_newlines=True)
    return done.returncode, done.stdout, done.stderr


def mount():
    client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
    client.conf_set("client_mount_timeout", "30")
    client.mount(filesystem_name=filesystem.encode())
    return client


def create(client, name):
    """Reports whether the client can make a file with data within 20 seconds."""
    result = []

    def work():
        try:
            file = client.open(("/" + name).encode(), os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
            client.write(file, b"data", 0)
            client.fsync(file, 0)
            client.close(file)
            result.append(True)
        except cephfs.Error as error:
            print("%s: %s" % (name, error), file=sys.stderr)
            result.append(False)

    thread = threading.Thread(target=work, daemon=True)
    thread.start()
    thread.join(20)
    return result == [True]


def sessions():
    code, out, err = ceph("tell", "mds.%s:0" % filesystem, "client", "ls")
    if code != 0:
        sys.exit("client ls: %d %s" % (code, err))
    return {session["id"]: session["inst"] for session in json.loads(out)}


clients = [mount() for _ in range(3)]
ids = [client.get_instance_id() for client in clients]
before = sessions()
# An instance is "client.ID ADDRESS", and the address ends in a nonce of its own.
nonces = [before[i].rsplit("/", 1)[1] for i in ids]
if len(set(nonces)) != 3:
    sys.exit("the clients share a nonce: %s" % nonces)


def observe(step):
    now = sessions()
    code, out, err = ceph("osd", "dump", "--format", "json")
    if code != 0:
        sys.exit("osd dump: %d %s" % (code, err))
    blocked = {address.rsplit("/", 1)[1] for address in json.loads(out)["blocklist"]}
    return [
        {"session": ids[i] in now, "blocked": nonces[i] in blocked, "writes": create(clients[i], "%s-%d" % (step, i))}
        for i in range(3)
    ]


out = {"start": observe("start")}
for step, filters in (("by_id", ["id=%d" % ids[2]]), ("no_filter", [])):
    code, stdout, stderr = ceph("tell", "mds.%s:0" % filesystem, "client", "evict", *filters)
    out[step] = {"exit": code, "output": stdout + stderr, "clients": observe(step)}
print(json.dumps(out), flush=True)
# An evicted client can wait for the MDS in an unmount.
os._exit(0)
