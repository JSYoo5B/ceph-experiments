"""Two clients write to a file each until the program is killed.

Arguments: filesystem, file for the states. Every second the program replaces this file with
a JSON list that has the ID of each client and whether its last write reached the OSDs.
"""
import json
import os
import sys
import threading
import time

import cephfs

states = []


def run(state):
    fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
    fs.mount(filesystem_name=sys.argv[1].encode())
    state["id"] = fs.get_instance_id()
    fd = fs.open("/%d" % state["id"], os.O_CREAT | os.O_WRONLY, 0o644)
    while True:
        try:
            fs.write(fd, b"x" * 4096, 0)
            fs.fsync(fd, 0)
            state["writes"], state["at"] = True, time.time()
        except cephfs.Error:
            state["writes"] = False
        time.sleep(0.5)


for _ in range(2):
    states.append({"id": 0, "writes": False, "at": 0})
    threading.Thread(target=run, args=(states[-1],), daemon=True).start()
while True:
    with open(sys.argv[2] + ".new", "w") as out:
        # A write that hangs counts as failed after 10 seconds.
        json.dump([{"id": s["id"], "writes": s["writes"] and time.time() - s["at"] < 10} for s in states], out)
    os.rename(sys.argv[2] + ".new", sys.argv[2])
    time.sleep(1)
