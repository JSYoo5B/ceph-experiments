# Start of every other program here: opens libcephfs handles for the
# administrator or for one principal, and names an errno the way the programs
# report it.
import cephfs, errno, json, os, sys, threading
deadline = threading.Timer(90, lambda: os._exit(124))
deadline.daemon = True
deadline.start()
def handle(user=None, keyring=None):
    fs = cephfs.LibCephFS(conffile='/etc/ceph/ceph.conf', auth_id=user) if user else cephfs.LibCephFS(conffile='/etc/ceph/ceph.conf')
    if keyring:
        fs.conf_set('keyring', keyring)
    fs.conf_set('client_mount_timeout', '20')
    return fs
def code(error):
    return errno.errorcode.get(abs(error.args[0]), str(error.args[0]))
def attempt(operation):
    try:
        operation()
        return 'ok'
    except cephfs.Error as error:
        return code(error)
def read(fs, path):
    try:
        fd = fs.open(path.encode(), 'r')
    except cephfs.Error as error:
        return code(error)
    try:
        return fs.read(fd, 0, 64).decode()
    finally:
        fs.close(fd)
def write(fs, path, data):
    fd = fs.open(path.encode(), 'w', 0o644)
    fs.write(fd, data.encode(), 0)
    fs.fsync(fd, 0)
    fs.close(fd)
