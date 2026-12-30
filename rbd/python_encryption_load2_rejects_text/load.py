# Makes an encrypted image, a clone and a clone of the clone, each with its own passphrase, and
# prints whether the functions of the binding open them.
import json
import sys

import rados
import rbd

pool = sys.argv[1]
LUKS2 = rbd.RBD_ENCRYPTION_FORMAT_LUKS2
data = b"written to the first image"
names = ["first", "second", "third"]
keys = {name: "tc-passphrase-" + name.ljust(6, "x") for name in names}


def attempt(io, name, load):
    with rbd.Image(io, name) as image:
        try:
            load(image)
        except rbd.PermissionError:
            return "refused"
        return "opened" if image.read(0, len(data)) == data else "wrong data"


def specs(name, convert):
    # The first passphrase is that of the image itself, and the last that of its oldest ancestor.
    chain = names[: names.index(name) + 1]
    return [(LUKS2, convert(keys[n])) for n in reversed(chain)]


with rados.Rados(conffile="/etc/ceph/ceph.conf") as cluster, cluster.open_ioctx(pool) as io:
    api = rbd.RBD()
    api.create(io, "first", 64 << 20, old_format=False, features=rbd.RBD_FEATURE_LAYERING)
    for i, name in enumerate(names):
        if i:
            with rbd.Image(io, names[i - 1]) as parent:
                parent.create_snap("snap")
                parent.protect_snap("snap")
            api.clone(io, names[i - 1], "snap", io, name, features=rbd.RBD_FEATURE_LAYERING)
        with rbd.Image(io, name) as image:
            image.encryption_format(LUKS2, keys[name].encode())
        if not i:
            with rbd.Image(io, name) as image:
                image.encryption_load(LUKS2, keys[name].encode())
                image.write(data, 0)
    wrong = "tc-passphrase-wrong"
    print(json.dumps({
        "Load": attempt(io, "first", lambda i: i.encryption_load(LUKS2, keys["first"])),
        "LoadWrong": attempt(io, "first", lambda i: i.encryption_load(LUKS2, wrong)),
        "Load2Wrong": attempt(io, "first", lambda i: i.encryption_load2([(LUKS2, wrong.encode())])),
        "One": attempt(io, "first", lambda i: i.encryption_load2(specs("first", str))),
        "Two": attempt(io, "second", lambda i: i.encryption_load2(specs("second", str))),
        "Bytes": attempt(io, "third", lambda i: i.encryption_load2(specs("third", str.encode))),
        "Text": attempt(io, "third", lambda i: i.encryption_load2(specs("third", str))),
    }))
