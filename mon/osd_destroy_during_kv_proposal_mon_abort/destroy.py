"""Destroys the OSD argv[2] through the leader, whose address is argv[1].

With the key argv[3] another client sets this config-key 1.5 seconds before.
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


threads = []
if len(sys.argv) > 3:
    threads.append(threading.Thread(target=run, daemon=True, args=(connect(), "set"), kwargs={
        "prefix": "config-key set", "key": sys.argv[3], "val": "1"}))
threads.append(threading.Thread(target=run, daemon=True, args=(connect(), "destroy"), kwargs={
    "prefix": "osd destroy-actual", "id": osd, "yes_i_really_mean_it": True}))
for i, thread in enumerate(threads):
    if i:
        time.sleep(1.5)
    thread.start()
deadline = time.time() + 100
for thread in threads:
    thread.join(max(0, deadline - time.time()))
print(json.dumps(results), flush=True)
