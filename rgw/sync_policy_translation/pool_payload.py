import hashlib, json, os, rados, sys, threading
pool, size, expected_hash = sys.argv[1:]
size = int(size)
assert 0 < size < 4 * 1024 * 1024, 'fixture must fit in one native RGW stripe'
deadline = threading.Timer(45, lambda: os._exit(124))
deadline.daemon = True
deadline.start()
match = None
observed = []
with rados.Rados(conffile='/etc/ceph/ceph.conf', name='client.admin',
                 conf={'rados_mon_op_timeout': '15', 'rados_osd_op_timeout': '15'}) as cluster:
    with cluster.open_ioctx(pool) as io:
        for index, obj in enumerate(io.list_objects()):
            assert index < 32, 'unexpected object count in fresh placement data pool'
            native_size, _ = obj.stat()
            observed.append({'object': obj.key, 'size': native_size})
            if native_size != size:
                continue
            data = obj.read(size + 1)
            actual_hash = hashlib.sha256(data).hexdigest()
            if len(data) == size and actual_hash == expected_hash:
                match = {'pool': pool, 'object': obj.key, 'size': len(data), 'sha256': actual_hash}
                break
assert match is not None, 'exact S3 payload absent from actual pool: ' + json.dumps(observed)
deadline.cancel()
print(json.dumps(match, sort_keys=True))
