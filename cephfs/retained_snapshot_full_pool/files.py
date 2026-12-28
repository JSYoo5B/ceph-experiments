# Mounts the filesystem with a libcephfs client of its own and runs one of two
# modes. "write" writes the content of a label (its SHA-256 repeated to the
# given size) to a file, replacing what it held, and syncs it. "observe" reads
# each named file and reports its size and SHA-256 or the errno, lists each
# named directory, and parses the subvolume metadata file by section.
import cephfs,configparser,errno,hashlib,json,os,sys
mode,filesystem,spec=sys.argv[1],sys.argv[2],json.loads(sys.argv[3])
fs=cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout","30")
fs.mount(filesystem_name=filesystem.encode())
def content(path):
    fd=fs.open(path.encode(),os.O_RDONLY)
    try:
        data=b""
        while True:
            chunk=fs.read(fd,len(data),1<<20)
            if not chunk:
                return data
            data+=chunk
    finally:
        fs.close(fd)
def read(path):
    try:
        data=content(path)
    except cephfs.Error as error:
        return dict(errno=error.errno)
    return dict(errno=0,size=len(data),sha256=hashlib.sha256(data).hexdigest())
def names(path):
    try:
        handle=fs.opendir(path.encode())
    except cephfs.Error as error:
        return dict(errno=error.errno,names=[])
    found=[]
    try:
        while True:
            item=fs.readdir(handle)
            if item is None:
                break
            if item.d_name not in (b".",b".."):
                found.append(item.d_name.decode())
    finally:
        fs.closedir(handle)
    return dict(errno=0,names=sorted(found))
def meta(path):
    try:
        data=content(path)
    except cephfs.Error as error:
        return dict(errno=error.errno,sections={})
    parser=configparser.ConfigParser(interpolation=None)
    parser.read_string(data.decode())
    return dict(errno=0,sections={s:dict(parser.items(s)) for s in parser.sections()})
try:
    out=dict(client=fs.get_instance_id())
    if mode=="write":
        block=hashlib.sha256(spec["label"].encode()).digest()
        data=block*(spec["size"]//len(block))
        fd=fs.open(spec["path"].encode(),os.O_WRONLY|os.O_CREAT|os.O_TRUNC,0o644)
        try:
            fs.write(fd,data,0)
            fs.fsync(fd,0)
        finally:
            fs.close(fd)
        out["sha256"]=hashlib.sha256(data).hexdigest()
    else:
        out["files"]={k:read(v) for k,v in spec["files"].items()}
        out["dirs"]={k:names(v) for k,v in spec["dirs"].items()}
        out["meta"]=meta(spec["meta"])
    print(json.dumps(out))
finally:
    fs.unmount()
    fs.shutdown()
