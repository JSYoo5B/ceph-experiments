# Mounts the filesystem and runs one of three modes. "prepare" makes the
# directories of the layout, sets their quotas and writes one file into each.
# "observe" waits, bounded, until every directory's recursive bytes are the
# layout's, keeps every reading, and then reads each directory's inode, quota
# attributes, recursive statistics and statfs once. "remove" unlinks the files,
# removes the quotas and the directories and reports what is left.
import cephfs,errno,json,os,sys,time
mode,filesystem,root=sys.argv[1],sys.argv[2],sys.argv[3].encode()
spec=json.loads(sys.argv[4])
fs=cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout","30")
fs.mount(filesystem_name=filesystem.encode())
def at(path):
    return root+b"/"+path.encode()
def quota(path,name):
    try:
        return int(fs.getxattr(path,name)),True
    except cephfs.Error as error:
        if error.errno!=errno.ENODATA:
            raise
        return 0,False
try:
    out=dict(client=fs.get_instance_id(),client_quota=fs.conf_get("client_quota"),client_quota_df=fs.conf_get("client_quota_df"))
    if mode=="prepare":
        fs.mkdir(root,0o755)
        for d in spec["dirs"]:
            path=at(d["path"])
            fs.mkdir(path,0o755)
            for name in ("max_bytes","max_files"):
                if d[name]:
                    fs.setxattr(path,"ceph.quota."+name,str(d[name]).encode(),0)
            fd=fs.open(path+b"/data",os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o644)
            try:
                fs.write(fd,bytes(spec["file_bytes"]),0)
                fs.fsync(fd,0)
            finally:
                fs.close(fd)
    elif mode=="observe":
        want={d["path"]:d["rbytes"] for d in spec["dirs"]}
        start=time.monotonic()
        out.update(polls=[],converged=False)
        while True:
            seen={path:int(fs.getxattr(at(path),"ceph.dir.rbytes")) for path in want}
            out["polls"].append(dict(after_ms=int((time.monotonic()-start)*1000),rbytes=seen))
            out["converged"]=seen==want
            if out["converged"] or time.monotonic()-start>spec["deadline_seconds"]:
                break
            time.sleep(2)
        out["dirs"]=[]
        for d in spec["dirs"]:
            path=at(d["path"])
            max_bytes,bytes_present=quota(path,"ceph.quota.max_bytes")
            max_files,files_present=quota(path,"ceph.quota.max_files")
            seen=dict(path=d["path"],inode=fs.stat(path).st_ino,max_bytes=max_bytes,max_bytes_present=bytes_present,
                      max_files=max_files,max_files_present=files_present)
            for name in ("rbytes","rfiles","rsubdirs"):
                seen[name]=int(fs.getxattr(path,"ceph.dir."+name))
            stat=fs.statfs(path)
            for name in ("f_bsize","f_blocks","f_bfree","f_bavail","f_files"):
                seen[name]=stat[name]
            out["dirs"].append(seen)
    else:
        failed=[]
        def attempt(what,call,*args):
            try:
                call(*args)
            except cephfs.Error as error:
                if error.errno!=errno.ENOENT:
                    failed.append("%s: %s"%(what,error))
        for d in reversed(spec["dirs"]):
            path=at(d["path"])
            attempt("unlink "+d["path"],fs.unlink,path+b"/data")
            for name in ("max_bytes","max_files"):
                if d[name]:
                    attempt("remove %s of %s"%(name,d["path"]),fs.setxattr,path,"ceph.quota."+name,b"0",0)
            attempt("rmdir "+d["path"],fs.rmdir,path)
        attempt("rmdir the root",fs.rmdir,root)
        try:
            fs.stat(root)
            failed.append("the root is still there")
        except cephfs.Error as error:
            if error.errno!=errno.ENOENT:
                failed.append("stat the root: %s"%error)
        out["failed"]=failed
    print(json.dumps(out))
finally:
    fs.unmount()
    fs.shutdown()
