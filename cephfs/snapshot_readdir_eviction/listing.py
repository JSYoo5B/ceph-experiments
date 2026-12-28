# Mounts the filesystem with a libcephfs client of its own and runs one of
# three modes. "prepare" fills "dir" with the snapshot's files and "other"
# with the files to look up, snapshots "dir" and replaces its files with the
# live ones. "list" mounts with the given client_cache_size (0 keeps the
# default) and the client's log in a file of its own, opens the snapshot
# directory, reads the first entries, looks up every file of "other", waits,
# reads the rest through the same handle and lists "dir" half a second later,
# so that the log's millisecond timestamps tell the two listings apart; after
# the unmount it reads from the client's log the readdir requests it sent for
# the snapshot handle and whether it dropped its dentry of the snapshot
# between the two reads, and removes the log. "remove" removes the snapshot
# and everything below the root and reports what is left.
import cephfs,datetime,errno,json,os,sys,time
mode,filesystem,root=sys.argv[1],sys.argv[2],sys.argv[3]
spec=json.loads(sys.argv[4])
fs=cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout","30")
log=None
if mode=="list":
    log="/tmp/snapshot-readdir-eviction-%d.log"%os.getpid()
    for name,value in (("log_file",log),("log_to_file","true"),("log_to_stderr","false"),("err_to_stderr","false"),("debug_client","15")):
        fs.conf_set(name,value)
    if spec["cache"]:
        fs.conf_set("client_cache_size",str(spec["cache"]))
fs.mount(filesystem_name=filesystem.encode())
def at(*names):
    return "/".join((root,)+names).encode()
def touch(path):
    fs.close(fs.open(path,os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o644))
def take(handle,limit):
    found=[]
    while limit is None or len(found)<limit:
        item=fs.readdir(handle)
        if item is None:
            break
        if item.d_name not in (b".",b".."):
            found.append(item.d_name.decode())
    return found
def listing(path):
    handle=fs.opendir(path)
    try:
        return take(handle,None)
    finally:
        fs.closedir(handle)
out=dict(client=fs.get_instance_id())
marks=[]
try:
    if mode=="prepare":
        for directory in ((),("dir",),("other",)):
            fs.mkdir(at(*directory),0o755)
        for name in spec["snapshot_names"]:
            touch(at("dir",name))
        for name in spec["other_names"]:
            touch(at("other",name))
        fs.mkdir(at("dir",".snap",spec["snapshot"]),0o755)
        for name in spec["snapshot_names"]:
            fs.unlink(at("dir",name))
        for name in spec["live_names"]:
            touch(at("dir",name))
    elif mode=="list":
        out["cache"]=int(fs.conf_get("client_cache_size"))
        handle=fs.opendir(at("dir",".snap",spec["snapshot"]))
        try:
            names=take(handle,spec["first"])
            out["first"]=len(names)
            marks.append(time.time())
            for name in spec["other_names"]:
                fs.stat(at("other",name))
            out["stats"]=len(spec["other_names"])
            time.sleep(spec["settle"])
            marks.append(time.time())
            names+=take(handle,None)
            marks.append(time.time())
        finally:
            fs.closedir(handle)
        time.sleep(0.5)
        out["names"]=names
        out["live"]=listing(at("dir"))
    else:
        failed=[]
        def attempt(what,call,*args):
            try:
                call(*args)
            except cephfs.Error as error:
                if error.errno!=errno.ENOENT:
                    failed.append("%s: %s"%(what,error))
        attempt("rmdir the snapshot",fs.rmdir,at("dir",".snap",spec["snapshot"]))
        for directory in ("dir","other"):
            try:
                for name in listing(at(directory)):
                    attempt("unlink "+name,fs.unlink,at(directory,name))
            except cephfs.Error as error:
                if error.errno!=errno.ENOENT:
                    failed.append("list %s: %s"%(directory,error))
            attempt("rmdir "+directory,fs.rmdir,at(directory))
        attempt("rmdir the root",fs.rmdir,at())
        try:
            fs.stat(at())
            failed.append("the root is still there")
        except cephfs.Error as error:
            if error.errno!=errno.ENOENT:
                failed.append("stat the root: %s"%error)
        out["failed"]=failed
finally:
    fs.unmount()
    fs.shutdown()
if mode=="list":
    out.update(requests=0,head_requests=0,trimmed=False,evidence=[])
    trim="trim_dentry unlinking dn %s in dir"%spec["snapshot"]
    with open(log,errors="replace") as lines:
        for line in lines:
            request="send_request client_request(" in line and " readdir #" in line
            if not request and trim not in line:
                continue
            at_time=datetime.datetime.strptime(line.split(" ",1)[0],"%Y-%m-%dT%H:%M:%S.%f%z").timestamp()
            if request and at_time<=marks[2]:
                out["requests"]+=1
                if "//"+spec["snapshot"]+" " not in line:
                    out["head_requests"]+=1
                    if out["head_requests"]<=2:
                        out["evidence"].append(line.strip()[:240])
            elif not request and marks[0]<=at_time<=marks[1]:
                out["trimmed"]=True
                out["evidence"].append(line.strip()[:240])
    out["log_bytes"]=os.path.getsize(log)
    os.unlink(log)
print(json.dumps(out))
