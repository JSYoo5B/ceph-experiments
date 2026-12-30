"""Compares diff_iterate for a plain and an encrypted image in the pool argv[1].

Prints for each image the extents with data as [offset, length], with and without
whole_object, and whether the image has the feature fast-diff with a valid object map.
"""
import json
import sys

import rados
import rbd

MIB = 1 << 20
FEATURES = (rbd.RBD_FEATURE_LAYERING | rbd.RBD_FEATURE_EXCLUSIVE_LOCK
            | rbd.RBD_FEATURE_OBJECT_MAP | rbd.RBD_FEATURE_FAST_DIFF)
PASSPHRASE = b"temporary-fixture-key"


def extents(image, whole_object):
    found = []

    def add(offset, length, exists):
        if exists:
            found.append([offset, length])

    image.diff_iterate(0, image.size(), None, add, True, whole_object)
    return sorted(found)


cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rbd_cache", "false")
cluster.connect()
ioctx = cluster.open_ioctx(sys.argv[1])
result = {}
for name in ("plain", "encrypted"):
    rbd.RBD().create(ioctx, name, 64 * MIB, order=22, old_format=False, features=FEATURES)
    if name == "encrypted":
        with rbd.Image(ioctx, name) as image:
            image.encryption_format(rbd.RBD_ENCRYPTION_FORMAT_LUKS1, PASSPHRASE)
    with rbd.Image(ioctx, name) as image:
        if name == "encrypted":
            image.encryption_load(rbd.RBD_ENCRYPTION_FORMAT_LUKS1, PASSPHRASE)
        size = image.size()
        for offset in (0, 20 * MIB):
            image.write(b"x" * 4096, offset)
        image.flush()
        result[name] = {"size": size, "parts": extents(image, False), "objects": extents(image, True)}
        # Without a valid map a diff lists the snapshots of each object instead. That path
        # reports the right whole objects on every version.
        result[name]["fast_diff"] = (bool(image.features() & rbd.RBD_FEATURE_FAST_DIFF)
                                     and not image.flags() & rbd.RBD_FLAG_FAST_DIFF_INVALID)
print(json.dumps(result))
