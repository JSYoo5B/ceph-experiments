"""Reads an encrypted image before, during and after its migration to pool argv[1].

Prints what each read returned: "plaintext", "raw" for bytes that the encrypted image
has at the printed offset, or "other".
"""
import json
import os
import sys
import tempfile

import rados
import rbd

MIB = 1 << 20
PATTERN = bytes(range(256)) * (MIB // 256)
PASSPHRASE = b"temporary-fixture-key"
LUKS1 = rbd.RBD_ENCRYPTION_FORMAT_LUKS1


def read(name):
    with rbd.Image(ioctx, name) as image:
        image.encryption_load(LUKS1, PASSPHRASE)
        data = image.read(0, MIB)
    if data == PATTERN:
        return {"content": "plaintext"}
    offset = raw.find(data) if any(data) else -1
    return {"content": "raw", "offset": offset} if offset >= 0 else {"content": "other"}


cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rbd_cache", "false")
cluster.connect()
ioctx = cluster.open_ioctx(sys.argv[1])
api = rbd.RBD()
api.create(ioctx, "source", 16 * MIB, old_format=False, features=rbd.RBD_FEATURE_LAYERING)
with rbd.Image(ioctx, "source") as image:
    image.encryption_format(LUKS1, PASSPHRASE)
with rbd.Image(ioctx, "source") as image:
    image.encryption_load(LUKS1, PASSPHRASE)
    header = 16 * MIB - image.size()
    image.write(PATTERN, 0)
    image.flush()
with rbd.Image(ioctx, "source") as image:
    raw = image.read(0, 16 * MIB)
result = {"header": header, "source": read("source")}
with tempfile.TemporaryDirectory() as directory:
    path = os.path.join(directory, "image.raw")
    with open(path, "wb") as f:
        f.write(raw)
    spec = {"type": "raw", "stream": {"type": "file", "file_path": path}}
    api.migration_prepare_import(json.dumps(spec), ioctx, "target", features=rbd.RBD_FEATURE_LAYERING)
    result["prepared"] = read("target")
    api.migration_execute(ioctx, "target")
    api.migration_commit(ioctx, "target")
result["committed"] = read("target")
print(json.dumps(result))
