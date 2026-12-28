# Mounts the filesystem with a libcephfs client of its own and runs one of
# four modes. "prepare" makes each directory with its two files, snapshots it
# as s1, writes to the changed file and snapshots it as s2. "warm" does, for
# each directory on one mount: list the s2 state of "sub" entry by entry, read
# the snapdiff of "sub" between s1 and s2 to its end, and list the s2 state
# again through a new handle. "fresh" only lists the s2 state of each
# directory. "remove" removes the snapshots and everything below the root and
# reports what is left.
import cephfs,errno,json,os,sys
mode,filesystem,root=sys.argv[1],sys.argv[2],sys.argv[3]
dirs=json.loads(sys.argv[4])
fs=cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout","30")
fs.mount(filesystem_name=filesystem.encode())
def at(*names):
    return "/".join((root,)+names).encode()
def listing(path):
    handle=fs.opendir(path)
    found=[]
    try:
        while True:
            item=fs.readdir(handle)
            if item is None:
                break
            if item.d_name not in (b".",b".."):
                found.append(dict(name=item.d_name.decode(),next=item.d_off))
    finally:
        fs.closedir(handle)
    return found
out=dict(client=fs.get_instance_id())
try:
    if mode=="prepare":
        fs.mkdir(at(),0o755)
        for d in dirs:
            fs.mkdir(at(d["name"]),0o755)
            fs.mkdir(at(d["name"],"sub"),0o755)
            for name in d["files"]:
                fs.close(fs.open(at(d["name"],"sub",name),os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o644))
            fs.mkdir(at(d["name"],".snap","s1"),0o755)
            fd=fs.open(at(d["name"],"sub",d["changed"]),os.O_WRONLY,0o644)
            fs.write(fd,b"written between the snapshots",0)
            fs.fsync(fd,0)
            fs.close(fd)
            fs.mkdir(at(d["name"],".snap","s2"),0o755)
    elif mode=="warm":
        for d in dirs:
            run=dict(before=listing(at(d["name"],".snap","s2","sub")),diff=[])
            handle=fs.opensnapdiff(at(d["name"]),b"sub",b"s1",b"s2")
            try:
                while True:
                    item=handle.readdir()
                    if item is None:
                        break
                    if item.d_name not in (b".",b".."):
                        run["diff"].append(dict(name=item.d_name.decode(),snap=item.d_snapid))
            finally:
                handle.close()
            run["after"]=listing(at(d["name"],".snap","s2","sub"))
            out[d["name"]]=run
    elif mode=="fresh":
        for d in dirs:
            out[d["name"]]=listing(at(d["name"],".snap","s2","sub"))
    else:
        failed=[]
        def attempt(what,call,*args):
            try:
                call(*args)
            except cephfs.Error as error:
                if error.errno!=errno.ENOENT:
                    failed.append("%s: %s"%(what,error))
        for d in dirs:
            for snap in ("s1","s2"):
                attempt("rmdir snapshot %s of %s"%(snap,d["name"]),fs.rmdir,at(d["name"],".snap",snap))
            for name in d["files"]:
                attempt("unlink "+name,fs.unlink,at(d["name"],"sub",name))
            attempt("rmdir sub of "+d["name"],fs.rmdir,at(d["name"],"sub"))
            attempt("rmdir "+d["name"],fs.rmdir,at(d["name"]))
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
print(json.dumps(out))
