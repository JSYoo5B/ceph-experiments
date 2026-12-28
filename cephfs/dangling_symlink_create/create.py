# Mounts the filesystem with a libcephfs client of its own and runs one of
# four modes. "prepare" makes each case's directory with its files and
# symlinks. "act" reads each dangling symlink and its target and then runs the
# case's operation at an unused name, at a regular file, at a symlink to an
# existing file and at the dangling symlink, keeping each errno; a symlink it
# makes has the text it is given. "observe" reads every name of each case,
# "source" among them, with lstat and readlink and lists the directory of the
# symlink's target. "remove" removes everything below the root and reports
# what is left.
import cephfs,errno,json,os,stat,sys
mode,filesystem,root=sys.argv[1],sys.argv[2],sys.argv[3]
cases,payload=json.loads(sys.argv[4]),sys.argv[5].encode()
fs=cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
fs.conf_set("client_mount_timeout","30")
fs.mount(filesystem_name=filesystem.encode())
kinds={stat.S_IFDIR:"dir",stat.S_IFLNK:"symlink",stat.S_IFREG:"file"}
def at(case,*names):
    return "/".join((root,case["dir"])+names).encode()
def entry(path):
    try:
        st=fs.lstat(path)
    except cephfs.Error as error:
        if error.errno!=errno.ENOENT:
            raise
        return dict(type="")
    kind=kinds.get(stat.S_IFMT(st.st_mode),oct(st.st_mode))
    return dict(type=kind,inode=st.st_ino,target=fs.readlink(path,4096).decode() if kind=="symlink" else "")
def names(path):
    found=[]
    handle=fs.opendir(path)
    try:
        while True:
            item=fs.readdir(handle)
            if item is None:
                break
            if item.d_name not in (b".",b".."):
                found.append(item.d_name.decode())
    finally:
        fs.closedir(handle)
    return sorted(found)
def touch(path):
    fs.close(fs.open(path,os.O_CREAT|os.O_EXCL|os.O_WRONLY,0o644))
def create(case,name):
    path=at(case,name)
    try:
        if case["op"]=="mkdir":
            fs.mkdir(path,0o755)
        elif case["op"]=="symlink":
            fs.symlink(payload,path)
        elif case["op"]=="link":
            fs.link(at(case,"source"),path)
        else:
            fs.mknod(path,stat.S_IFREG|0o644,0)
        return 0
    except cephfs.Error as error:
        return error.errno
def remove(path,failed):
    try:
        if entry(path)["type"]=="dir":
            for name in names(path):
                remove(path+b"/"+name.encode(),failed)
            fs.rmdir(path)
        else:
            fs.unlink(path)
    except cephfs.Error as error:
        if error.errno!=errno.ENOENT:
            failed.append("%s: %s"%(path.decode(),error))
try:
    out=dict(client=fs.get_instance_id(),cases=[])
    if mode=="prepare":
        fs.mkdir(root.encode(),0o755)
        for case in cases:
            fs.mkdir(at(case),0o755)
            fs.mkdir(at(case,"there"),0o755)
            for name in ("kept","occupied","source"):
                touch(at(case,name))
            fs.symlink(case["live_target"].encode(),at(case,"live"))
            fs.symlink(case["link_target"].encode(),at(case,"link"))
    elif mode=="act":
        for case in cases:
            seen=dict(op=case["op"],form=case["form"],link_before=entry(at(case,"link")),target_before=entry(at(case,"there","absent")))
            for name in ("fresh","occupied","live","link"):
                seen[name]=create(case,name)
            out["cases"].append(seen)
    elif mode=="observe":
        for case in cases:
            seen=dict(op=case["op"],form=case["form"],target=entry(at(case,"there","absent")),there=names(at(case,"there")))
            for name in ("fresh","occupied","live","kept","source","link"):
                seen[name]=entry(at(case,name))
            out["cases"].append(seen)
    else:
        failed=[]
        remove(root.encode(),failed)
        if entry(root.encode())["type"]!="":
            failed.append("the root is still there")
        out["failed"]=failed
    print(json.dumps(out))
finally:
    fs.unmount()
    fs.shutdown()
