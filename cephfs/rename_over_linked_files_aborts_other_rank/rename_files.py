"""Renames "t" over "f" and then "u-link" over "f-link". Prints as JSON which renames had
returned after five seconds and which ones at the end.

Arguments: filesystem, "sync" to wait between the renames until the first one is in the
journal, or "pause" to let rank 1 write no journal until the five seconds are over.
"""
import json
import os
import subprocess
import sys
import threading
import time

import cephfs

filesystem, journal = sys.argv[1:]


def pause_journal(value):
    subprocess.run(["ceph", "tell", "mds.%s:1" % filesystem, "config", "set", "mds_log_pause", value],
                   check=True, stdout=subprocess.DEVNULL)


client = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
client.conf_set("client_mount_timeout", "60")
client.mount(filesystem_name=filesystem.encode())
# A new session needs the journal, so the client opens those with both ranks before the pause.
for path in ("/d/A/f", "/d/A/t", "/d/B/f-link", "/d/B/u-link", "/d/C/u"):
    client.stat(path)

returned = []


def rename():
    client.rename("/d/A/t", "/d/A/f")
    returned.append("first")
    if journal == "sync":
        client.sync_fs()
    client.rename("/d/B/u-link", "/d/B/f-link")
    returned.append("second")


if journal == "pause":
    pause_journal("true")
thread = threading.Thread(target=rename, daemon=True)
thread.start()
time.sleep(5)
early = list(returned)
if journal == "pause":
    pause_journal("false")
thread.join(60)
print(json.dumps({"Early": early, "Returned": returned}), flush=True)
# After the abort of an MDS an orderly end of the client can block.
os._exit(0)
