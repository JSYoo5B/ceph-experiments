# Runs after preamble.py. Requires EPERM for mounts outside /dir1, deletes the
# live directory in the phase "delete" and reads the live file and its copy in
# the snapshot.
user, keyring, name, phase = sys.argv[1:]
out = {}
for field, root in (('Root', b'/'), ('Sibling', b'/dir2')):
    fs = handle(user, keyring)
    try:
        fs.mount(mount_root=root, filesystem_name=name.encode())
    except cephfs.Error as error:
        if code(error) != 'EPERM':
            raise
        out[field] = code(error)
    else:
        raise RuntimeError('unexpected mount of ' + root.decode())
    finally:
        fs.shutdown()

fs = handle(user, keyring)
fs.mount(mount_root=b'/dir1', filesystem_name=name.encode())
if phase == 'delete':
    fs.unlink(b'/child/file')
    fs.rmdir(b'/child')
    out['Deleted'] = True
out['Live'] = read(fs, '/child/file')
path = '/.snap/before-delete/child/file'
out['Snapshot'] = read(fs, path)
try:
    out['Size'] = fs.stat(path.encode()).st_size
except cephfs.Error as error:
    out['StatError'] = code(error)
fs.unmount()
fs.shutdown()
print('PROBE ' + json.dumps(out))
