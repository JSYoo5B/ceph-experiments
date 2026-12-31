"""Destroys an OSD through the leader of the monitors, during the change of a config-key if
one is given:

1. A client sets the config-key.
2. After the given time another client destroys the OSD.

Arguments: address of the leader, ID of the OSD, and optionally the config-key and the seconds
between the two steps. Without them the program only does step 2.

Prints the results of the commands. One without an answer 100 seconds after the start
of the last one has none. A command that gets EAGAIN is sent again every second, until
an EAGAIN comes more than 30 seconds after the first request.
"""
import errno
import json
import sys
import threading
import time

import rados

leader, osd = sys.argv[1], int(sys.argv[2])
results = {}


def connect():
    cluster = rados.Rados(conffile="/etc/ceph/ceph.conf", conf={"mon_host": leader})
    cluster.connect()
    return cluster


def run(cluster, name, **command):
    refused, deadline = 0, time.time() + 30
    while True:
        code, _, message = cluster.mon_command(json.dumps(command), b"")
        if code != -errno.EAGAIN or time.time() > deadline:
            break
        refused += 1
        time.sleep(1)
    results[name] = {"code": code, "message": message, "refused": refused}


# Both clients connect before the first step, so that this takes no time between them.
threads = []
if len(sys.argv) > 3:
    change = threading.Thread(target=run, daemon=True, args=(connect(), "set"), kwargs={
        "prefix": "config-key set", "key": sys.argv[3], "val": "1"})
    threads.append(change)
destruction = threading.Thread(target=run, daemon=True, args=(connect(), "destroy"), kwargs={
    "prefix": "osd destroy-actual", "id": osd, "yes_i_really_mean_it": True})
threads.append(destruction)

# 1. Set the config-key.
if len(sys.argv) > 3:
    change.start()
    time.sleep(float(sys.argv[4]))

# 2. Destroy the OSD.
destruction.start()

deadline = time.time() + 100
for thread in threads:
    thread.join(max(0, deadline - time.time()))
print(json.dumps(results), flush=True)
