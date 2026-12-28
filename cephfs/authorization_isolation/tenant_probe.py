# Runs after preamble.py. Reads the reader's own file through libcephfs, and
# its own object and the one of the other subvolume through librados.
import rados
user, keyring, name, path, pool, namespace, obj, other_namespace, other_obj = sys.argv[1:]
fs = handle(user, keyring)
fs.mount(mount_root=path.encode(), filesystem_name=name.encode())
out = {'OwnFile': read(fs, '/data')}
fs.unmount()
fs.shutdown()
cluster = rados.Rados(conffile='/etc/ceph/ceph.conf', name='client.' + user, conf={'keyring': keyring})
cluster.connect(timeout=10)
try:
    with cluster.open_ioctx(pool) as io:
        for key, ns, o in (('OwnObject', namespace, obj), ('OtherObject', other_namespace, other_obj)):
            io.set_namespace(ns)
            try:
                out[key] = io.read(o).decode()
            except rados.Error as error:
                out[key] = errno.errorcode.get(abs(error.errno), str(error.errno)) if error.errno else type(error).__name__
finally:
    cluster.shutdown()
print('PROBE ' + json.dumps(out))
