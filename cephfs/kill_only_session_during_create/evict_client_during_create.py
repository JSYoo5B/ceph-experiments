"""Evicts the session of a client.

Arguments: filesystem, number of clients, "true" if the first client, whose session is
evicted, creates a file that waits for the journal of the MDS. Prints the number of sessions,
whether the create waited, whether the MDS then had the session in the state "killing", and
whether the command succeeded. The clients are in this process, because they end with it.
"""
import json
import os
import subprocess
import sys
import threading
import time

import cephfs

name, count, with_create = sys.argv[1], int(sys.argv[2]), sys.argv[3] == "true"
mds = "mds.%s:0" % name


def ceph(*args):
    out = subprocess.check_output(("ceph",) + args + ("--format", "json"), timeout=60)
    return json.loads(out.decode().strip() or "null")


def mount():
    fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
    fs.mount(filesystem_name=name.encode())
    # The MDS then has the root directory and needs no read for the create.
    directory = fs.opendir("/")
    while fs.readdir(directory):
        pass
    fs.closedir(directory)
    return fs


def waiting():
    return any(" create " in op["description"] and "journal" in op["type_data"]["flag_point"]
               for op in ceph("tell", mds, "dump_ops_in_flight")["ops"])


def killing():
    return any(s["id"] == session and s["state"] == "killing" for s in ceph("tell", mds, "session", "ls"))


def wait_for(probe, seconds):
    for _ in range(seconds):
        if probe():
            return True
        time.sleep(1)
    return False


def create():
    try:
        clients[0].open("/file", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
    except cephfs.Error:
        # The session has ended.
        pass


# 1. The clients mount the filesystem.
clients = [mount() for _ in range(count)]
session = clients[0].get_instance_id()
result = {"sessions": len(ceph("tell", mds, "session", "ls")), "waited": False, "killing": False}

# 2. The journal of the MDS stops, and the first client creates a file.
if with_create:
    ceph("osd", "set", "pause")
    threading.Thread(target=create, daemon=True).start()
    result["waited"] = wait_for(waiting, 30)

# 3. The session is evicted. Other commands get an answer during "session evict", but not
# during "session kill".
evict = subprocess.Popen(["ceph", "tell", mds, "session", "evict", "id=%d" % session],
                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)

# 4. The journal goes on when the MDS has the session in the state "killing".
if with_create:
    result["killing"] = wait_for(killing, 60)
    ceph("osd", "unset", "pause")

# 5. The MDS answers when the end of the session is in the journal, behind the create.
try:
    result["ended"] = evict.wait(30) == 0
except subprocess.TimeoutExpired:
    evict.kill()
    result["ended"] = False
print(json.dumps(result), flush=True)
# A regular exit would wait for the client without a session.
os._exit(0)
