"""Reads a part of an RBD image with sparse reads.

Arguments: pool, image, offset, length. Prints how many bytes have data and how many are
zero, or the name of the error, and the size of the reply of the OSD.
"""
import errno
import json
import re
import sys

import rados
import rbd

pool, name, offset, length = sys.argv[1], sys.argv[2], int(sys.argv[3]), int(sys.argv[4])
cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
# librbd uses a sparse read for a request of at least this size. The default is 64 KiB.
cluster.conf_set("rbd_sparse_read_threshold_bytes", "1")
# Without the cache the request goes to the OSD as it is.
cluster.conf_set("rbd_cache", "false")
# At this level the client logs each request and the size of each reply.
LOG = "/tmp/read_image_sparse.log"
open(LOG, "w").close()
cluster.conf_set("log_file", LOG)
cluster.conf_set("log_to_file", "true")
cluster.conf_set("debug_objecter", "10/10")
cluster.connect()
result = {"Error": "", "Data": 0, "Zeros": 0, "Reply": 0}
with cluster.open_ioctx(pool) as ioctx, rbd.Image(ioctx, name, read_only=True) as image:
    try:
        data = image.read(offset, length)
        result["Zeros"] = data.count(b"\0")
        result["Data"] = len(data) - result["Zeros"]
    except rbd.Error as error:
        result["Error"] = errno.errorcode.get(abs(error.errno), str(error))
cluster.shutdown()

with open(LOG) as file:
    log = file.read()
requests = re.findall(r"_op_submit oid .*\[sparse-read [^\]]*\].* tid (\d+) ", log)
if len(requests) != 1:
    sys.exit(f"the client sent {len(requests)} sparse reads, want 1")
reply = re.search(rf"handle_osd_op_reply {requests[0]} .*?\n.* op 0 rval 0 len (\d+)", log, re.DOTALL)
if not reply:
    sys.exit("the log has no reply to the sparse read")
result["Reply"] = int(reply[1])
print(json.dumps(result))
