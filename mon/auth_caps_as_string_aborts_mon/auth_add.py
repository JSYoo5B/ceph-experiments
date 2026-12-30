# Sends "auth add" for the entity argv[1] with the caps in the JSON document
# argv[2], without the argument check of the ceph command.
import errno
import json
import sys

import rados

cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
# A client whose monitor goes away sends the command to the next one. This ends
# the wait for an answer once the quorum is lost.
cluster.conf_set("rados_mon_op_timeout", "45")
cluster.connect()
code, _, message = cluster.mon_command(json.dumps({
    "prefix": "auth add",
    "entity": sys.argv[1],
    "caps": json.loads(sys.argv[2]),
}), b"")
print(json.dumps({
    "answered": code != -errno.ETIMEDOUT,
    "code": code,
    "message": message,
}))
