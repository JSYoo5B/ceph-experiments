"""Kills the session of a client of the filesystem argv[1].

With "create" among the arguments a create of this client waits for the journal of
the MDS at this moment, because the OSDs are paused. With "other" another client
has a session too. Prints the number of sessions, whether the create waited, whether the
MDS then had the session in the state "killing", and whether the end of the session
succeeded.
"""
import json
import os
import subprocess
import sys
import threading
import time

import cephfs

name, options = sys.argv[1], sys.argv[2:]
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
        victim.open("/%s" % "-".join(["file"] + options), os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o644)
    except cephfs.Error:
        # The session has ended.
        pass


victim = mount()
other = mount() if "other" in options else None
result = {"sessions": len(ceph("tell", mds, "session", "ls")), "waited": False, "killing": False}
if "create" in options:
    ceph("osd", "set", "pause")
    threading.Thread(target=create, daemon=True).start()
    result["waited"] = wait_for(waiting, 30)
session = victim.get_instance_id()
# Other commands get an answer during "session evict", but not during "session kill".
evict = subprocess.Popen(["ceph", "tell", mds, "session", "evict", "id=%d" % session],
                         stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
if "create" in options:
    result["killing"] = wait_for(killing, 60)
    ceph("osd", "unset", "pause")
# The MDS answers when the end of the session is in the journal, behind the create.
try:
    result["ended"] = evict.wait(30) == 0
except subprocess.TimeoutExpired:
    evict.kill()
    result["ended"] = False
if other:
    try:
        other.shutdown()
    except cephfs.Error:
        pass
subprocess.check_output(["ceph", "osd", "blocklist", "clear"], stderr=subprocess.DEVNULL, timeout=60)
print(json.dumps(result), flush=True)
# A regular exit would wait for the client without a session.
os._exit(0)
