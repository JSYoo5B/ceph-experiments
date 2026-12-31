"""Writes to an image and asks with diff_iterate which parts of it have data.

Arguments: pool/image, passphrase of its LUKS1 encryption or an empty one, offsets of the
writes. Prints the size of the image, the extents with data as [offset, length], without
and with whole_object, and whether the image has the feature fast-diff with a valid object
map.
"""
import json
import sys

import rados
import rbd

(pool, name), passphrase = sys.argv[1].split("/"), sys.argv[2].encode()
offsets = [int(offset) for offset in sys.argv[3:]]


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
ioctx = cluster.open_ioctx(pool)
with rbd.Image(ioctx, name) as image:
    if passphrase:
        image.encryption_load(rbd.RBD_ENCRYPTION_FORMAT_LUKS1, passphrase)
    result = {"size": image.size()}

    # 1. Write 4 KiB at each offset.
    for offset in offsets:
        image.write(b"x" * 4096, offset)
    image.flush()

    # 2. Ask for the written parts.
    result["parts"] = extents(image, False)

    # 3. Ask for the objects.
    result["objects"] = extents(image, True)

    # Without a valid map a diff lists the snapshots of each object instead. That path
    # reports the right whole objects on every version.
    result["fast_diff"] = (bool(image.features() & rbd.RBD_FEATURE_FAST_DIFF)
                           and not image.flags() & rbd.RBD_FLAG_FAST_DIFF_INVALID)
print(json.dumps(result))
