import rados, rbd, sys
if not __debug__:
    raise RuntimeError("Python assertions must be enabled")
pool, phase = sys.argv[1:]
with rados.Rados(conffile="/etc/ceph/ceph.conf", conf={"rados_mon_op_timeout": "10", "rados_osd_op_timeout": "10"}) as cluster:
    with cluster.open_ioctx(pool) as io:
        api = rbd.RBD()
        for namespace in ["", "foreign"]:
            io.set_namespace(namespace)
            expected = ("untouched-namespace:" + namespace).encode() * 4096
            if phase == "seed":
                api.create(io, "sentinel", 8 << 20, old_format=False, features=rbd.RBD_FEATURE_LAYERING)
                with rbd.Image(io, "sentinel") as image:
                    assert image.write(expected, 0) == len(expected)
                    image.flush()
                    original_id = image.id()
                api.trash_move(io, "sentinel", delay=0)
                assert api.trash_get(io, original_id)["name"] == "sentinel"
            else:
                entries = list(api.trash_list(io))
                assert len(entries) == 1 and entries[0]["name"] == "sentinel", "namespace sentinel missing or extra trash"
                original_id = entries[0]["id"]
                api.trash_restore(io, original_id, "sentinel")
                with rbd.Image(io, "sentinel") as image:
                    assert image.id() == original_id
                    assert image.read(0, len(expected)) == expected, "foreign sentinel bytes changed"
                api.remove(io, "sentinel")
