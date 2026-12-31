"""Asks a named manager for its configuration, which has the name of the daemon.

Argument: name of the manager. Prints whether there was an answer, its code and the name in it.
"""
import errno
import json
import os
import sys

import rados

cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
# This also limits the wait for a manager.
cluster.conf_set("rados_mon_op_timeout", "20")
cluster.connect()
# The first command opens the session with the active manager.
code, _, message = cluster.mgr_command(json.dumps({"prefix": "pg stat"}), b"")
if code != 0:
    sys.exit(f"no session with the active manager: {code} {message}")
code, output, _ = cluster.mgr_command(json.dumps({"prefix": "config show"}), b"", target=sys.argv[1])
print(json.dumps({
    "answered": abs(code) != errno.ETIMEDOUT,
    "code": code,
    "daemon": json.loads(output)["name"] if code == 0 else "",
}), flush=True)
# A command that still waits must not get its answer while the client shuts down.
os._exit(0)
