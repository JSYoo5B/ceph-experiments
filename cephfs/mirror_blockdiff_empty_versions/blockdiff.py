# Changes the files of the mirrored directory, takes a snapshot of it and
# reports the snapshot, or only reports a snapshot ("read"). The directory holds
# f, the trigger file, and g, a file that always has data.
#
#   - baseline: both files get 1 MiB of data.
#   - control: f is truncated to nothing and extended to 4096 bytes without
#     data, so its first object is empty after a version with data; the
#     first 64 KiB of g are rewritten.
#   - trigger: one byte is written to f and flushed, which makes the object
#     store keep the empty object as the version of the previous snapshot;
#     then f is truncated and extended as before, so the head is empty too.
#     g is not touched, so f is the only changed file of the snapshot.
import cephfs,hashlib,json,os,sys
filesystem,phase,snapshot=sys.argv[1:4]
fs=cephfs.LibCephFS(conffile='/etc/ceph/ceph.conf',auth_id='admin')
fs.conf_set('client_mount_timeout','30')
fs.mount(filesystem_name=filesystem.encode())
root,mib='/probe',1<<20
def write(path,data,flags=os.O_WRONLY):
    fd=fs.open(path,flags,0o640)
    try:
        assert fs.write(fd,data,0)==len(data)
        fs.fsync(fd,False)
    finally:
        fs.close(fd)
def hole(path):
    fs.truncate(path,0)
    fs.truncate(path,4096)
def read(directory):
    files={}
    for name in ('f','g'):
        path=directory+'/'+name
        fd=fs.open(path,os.O_RDONLY)
        try:
            digest,offset=hashlib.sha256(),0
            while True:
                data=fs.read(fd,offset,mib)
                if not data:
                    break
                digest.update(data)
                offset+=len(data)
        finally:
            fs.close(fd)
        status=fs.stat(path)
        assert status.st_size==offset,'size %d, read %d bytes: %s'%(status.st_size,offset,path)
        files[name]={'ino':status.st_ino,'size':offset,'sha256':digest.hexdigest()}
    return files
try:
    path=root+'/.snap/'+snapshot
    if phase=='baseline':
        fs.mkdir(root,0o755)
        write(root+'/f',b'f'*mib,os.O_CREAT|os.O_WRONLY)
        write(root+'/g',b'g'*mib,os.O_CREAT|os.O_WRONLY)
    elif phase=='control':
        hole(root+'/f')
        write(root+'/g',b'2'*65536)
    elif phase=='trigger':
        write(root+'/f',b'x')
        hole(root+'/f')
    else:
        assert phase=='read','unknown phase: '+phase
    if phase!='read':
        fs.sync_fs()
        fs.mkdir(path,0o755)
    try:
        info=fs.snap_info(path)
    except cephfs.ObjectNotFound:
        print(json.dumps({'present':False,'name':snapshot}))
    else:
        print(json.dumps({'present':True,'id':info['id'],'name':snapshot,'files':read(path)}))
finally:
    fs.shutdown()
