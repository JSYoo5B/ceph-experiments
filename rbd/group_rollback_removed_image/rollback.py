"""Rolls back a group with all images of its snapshot and one with an image less.

The images are in the pool argv[1]. Prints the pattern that each image has.
"""
import json
import sys

import rados
import rbd

SIZE = 4096
PATTERNS = {b"1" * SIZE: "first", b"2" * SIZE: "second"}


def write(name, pattern):
    with rbd.Image(ioctx, name) as image:
        image.write(pattern * SIZE, 0)


def read(*names):
    found = []
    for name in names:
        with rbd.Image(ioctx, name) as image:
            found.append(PATTERNS.get(image.read(0, SIZE), "other"))
    return found


cluster = rados.Rados(conffile="/etc/ceph/ceph.conf")
cluster.conf_set("rbd_cache", "false")
cluster.connect()
ioctx = cluster.open_ioctx(sys.argv[1])
api = rbd.RBD()
images = {"same": ["a", "b"], "smaller": ["c", "d"]}
groups = {}
for group, names in images.items():
    api.group_create(ioctx, group)
    groups[group] = rbd.Group(ioctx, group)
    for name in names:
        api.create(ioctx, name, 4 << 20, old_format=False, features=rbd.RBD_FEATURE_LAYERING)
        groups[group].add_image(ioctx, name)
        write(name, b"1")
    groups[group].create_snap("snapshot")
    for name in names:
        write(name, b"2")

groups["same"].rollback_to_snap("snapshot")
result = {"same": read("a", "b")}
groups["smaller"].remove_image(ioctx, "d")
result["before"] = read("c", "d")
try:
    groups["smaller"].rollback_to_snap("snapshot")
    result["errno"] = 0
except rbd.OSError as error:
    result["errno"] = error.errno
result["after"] = read("c", "d")
print(json.dumps(result))
