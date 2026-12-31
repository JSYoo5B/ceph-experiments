"""Sends a command to the monitors without the argument check of the ceph command.

Arguments: client, keyring, command as a JSON document. Prints whether there was an answer, its
code and its message.
"""
import errno
import json
import sys

import rados

client, keyring, command = sys.argv[1:]
cluster = rados.Rados(name=client, conffile="/etc/ceph/ceph.conf")
if keyring:
    cluster.conf_set("keyring", keyring)
# A client whose monitor goes away sends the command to the next one. This ends
# the wait for an answer once the quorum is lost.
cluster.conf_set("rados_mon_op_timeout", "45")
cluster.connect()
code, _, message = cluster.mon_command(command, b"")
print(json.dumps({
    "answered": code != -errno.ETIMEDOUT,
    "code": code,
    "message": message,
}))
