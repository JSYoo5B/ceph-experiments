# Runs one phase on the four mirrored directories of a filesystem.
#
#   - checkpoint NAME: writes a payload that depends on the name into every
#     directory and takes the snapshot NAME of each.
#   - verify NAME: requires the exact payloads in the snapshots NAME.
#   - snapshot-checkpoint DIRECTORY NAME: prints the ID of one snapshot.
import cephfs
import json
import os
import sys

filesystem, phase, *args = sys.argv[1:]
fs = cephfs.LibCephFS(conffile='/etc/ceph/ceph.conf', auth_id='admin')
fs.conf_set('client_mount_timeout', '30')
fs.mount(filesystem_name=filesystem.encode())
directories = ['/daemon-a', '/daemon-b', '/daemon-c', '/daemon-d']
def payload(directory):
    return (snapshot + ':' + directory + ':').encode() * 1024 + bytes(range(256))
try:
    if phase == 'snapshot-checkpoint':
        root, name = args
        assert root.startswith('/') and '\x00' not in root, 'invalid snapshot root'
        assert name and name not in ('.', '..') and '/' not in name and '\x00' not in name, 'invalid snapshot name'
        snapshot_path = root.rstrip('/') + '/.snap/' + name
        info = fs.snap_info(snapshot_path)
        snapshot_id = info['id']
        assert type(snapshot_id) is int and 1 <= snapshot_id <= 18446744073709551613, 'invalid source snapshot ID'
        print(json.dumps({'id': snapshot_id, 'name': name}, sort_keys=True))
    else:
        snapshot, = args
        failures = []
        for directory in directories:
            root = directory.encode()
            path = root + b'/.snap/' + snapshot.encode()
            if phase == 'checkpoint':
                try:
                    fs.mkdir(root, 0o755)
                except cephfs.ObjectExists:
                    pass
                fd = fs.open(root + b'/payload', os.O_CREAT | os.O_WRONLY | os.O_TRUNC, 0o640)
                try:
                    data = payload(directory)
                    assert fs.write(fd, data, 0) == len(data)
                    fs.fsync(fd, False)
                finally:
                    fs.close(fd)
                fs.sync_fs()
                fs.mkdir(path, 0o755)
            elif phase == 'verify':
                try:
                    fd = fs.open(path + b'/payload', os.O_RDONLY)
                    try:
                        expected = payload(directory)
                        actual = fs.read(fd, 0, len(expected) + 1)
                    finally:
                        fs.close(fd)
                    result = 'matched' if actual == expected else 'byte mismatch'
                except cephfs.Error as error:
                    result = "read failed: " + str(error)
                print(directory, result, flush=True)
                if result != 'matched':
                    failures.append(directory)
            else:
                raise AssertionError('unknown phase: ' + phase)
        if failures:
            raise AssertionError('missing or wrong payloads: ' + repr(failures))
        print(phase + ' ' + snapshot + ': four directory snapshots checked')
finally:
    fs.shutdown()
