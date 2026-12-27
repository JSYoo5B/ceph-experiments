package cephfs_dangling_symlink_create_test

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"syscall"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
)

type liveState struct {
	Entries                             []string
	Link, Target, Source, Resolved      []uint64 // inode, mode, uid, gid, link count
	Destination, Content, SourceContent string
}

type collision struct {
	Operation string
	Errno     int
	After     liveState
}

type liveControl struct {
	Before liveState
	Calls  []collision
}

func checkLiveControl(c liveControl) error {
	b := c.Before
	if !slices.Equal(b.Entries, []string{"alias", "source", "target"}) || b.Destination != "target" || b.Content != "original" || b.SourceContent != "input" {
		return fmt.Errorf("unexpected initial directory or contents: %+v", b)
	}
	for name, m := range map[string][]uint64{"alias": b.Link, "source": b.Source, "target": b.Target} {
		kind := uint64(syscall.S_IFREG)
		if name == "alias" {
			kind = syscall.S_IFLNK
		}
		if len(m) != 5 || m[0] == 0 || m[1]&syscall.S_IFMT != kind || m[4] != 1 {
			return fmt.Errorf("invalid %s metadata: %v", name, m)
		}
	}
	if !slices.Equal(b.Target, b.Resolved) || b.Source[0] == b.Target[0] || b.Link[0] == b.Target[0] || b.Link[0] == b.Source[0] {
		return fmt.Errorf("unexpected inode identities: %+v", b)
	}
	ops := []string{"mkdir", "link", "mknod", "symlink"}
	if len(c.Calls) != len(ops) {
		return fmt.Errorf("got %d calls, want %d", len(c.Calls), len(ops))
	}
	for i, op := range ops {
		call := c.Calls[i]
		if call.Operation != op || call.Errno != int(syscall.EEXIST) {
			return fmt.Errorf("want %s EEXIST, got %q errno %d", op, call.Operation, call.Errno)
		}
		if !reflect.DeepEqual(b, call.After) {
			return fmt.Errorf("%s changed state or lost an observation: before %+v, after %+v", op, b, call.After)
		}
	}
	return nil
}

func TestCephFSCreateAtLiveSymlink(t *testing.T) {
	image := experiment.Image(t)
	cluster, client := harness.NewSingleImageCluster(t, harness.CEPHFSRun, image, harness.FunctionalOSDConfig(t))
	fs := cephfs.Filesystems(cluster)[0]
	if err := fs.WaitReady(t.Context()); err != nil {
		t.Fatal(err)
	}
	output := harness.ExecOutput(t, t.Context(), client, "python3", "-c", liveProbe, fs.FilesystemName)
	var c liveControl
	if err := json.Unmarshal([]byte(output), &c); err != nil {
		t.Fatal(err)
	}
	if err := checkLiveControl(c); err != nil {
		t.Fatal(err)
	}
	for _, call := range c.Calls {
		t.Logf("%s: EEXIST, live link and files unchanged", call.Operation)
	}
}

const liveProbe = `import cephfs
import json
import os
import stat
import sys
import uuid
from contextlib import ExitStack

fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
root = "/live-" + uuid.uuid4().hex
alias, source, target = [root + "/" + name for name in ("alias", "source", "target")]

def read(path):
    fd = fs.open(path, os.O_RDONLY)
    try:
        return fs.read(fd, 0, 4096).decode()
    finally:
        fs.close(fd)

def entries():
    handle = fs.opendir(root)
    try:
        names = []
        while True:
            entry = fs.readdir(handle)
            if entry is None:
                return sorted(names)
            if entry.d_name not in (b".", b".."):
                names.append(entry.d_name.decode())
    finally:
        fs.closedir(handle)

def metadata(s):
    values = [s.st_ino, s.st_mode, s.st_uid, s.st_gid, s.st_nlink]
    if None in values:
        raise RuntimeError("missing stat field")
    return values

def observe():
    link = fs.lstat(alias)
    file = fs.lstat(target)
    origin = fs.lstat(source)
    if not (stat.S_ISLNK(link.st_mode) and stat.S_ISREG(file.st_mode) and stat.S_ISREG(origin.st_mode)):
        raise RuntimeError("unexpected entry type")
    destination = fs.readlink(alias, 256).decode()
    if destination != "target":
        raise RuntimeError("unexpected link destination")
    resolved = fs.stat(alias)
    if resolved.st_ino != file.st_ino:
        raise RuntimeError("alias no longer resolves to target")
    return dict(Entries=entries(), Link=metadata(link), Target=metadata(file),
                Source=metadata(origin), Resolved=metadata(resolved),
                Destination=destination, Content=read(target), SourceContent=read(source))

with ExitStack() as stack:
    stack.callback(fs.shutdown)
    fs.mount(filesystem_name=sys.argv[1].encode())
    fs.mkdir(root, 0o700)
    stack.callback(fs.rmdir, root)
    for path, data in ((target, b"original"), (source, b"input")):
        fd = fs.open(path, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600)
        stack.callback(fs.unlink, path)
        try:
            if fs.write(fd, data, 0) != len(data):
                raise RuntimeError("short write")
        finally:
            fs.close(fd)
    fs.symlink("target", alias)
    stack.callback(fs.unlink, alias)
    before = observe()
    calls = []
    for name, create in (
        ("mkdir", lambda: fs.mkdir(alias, 0o700)),
        ("link", lambda: fs.link(source, alias)),
        ("mknod", lambda: fs.mknod(alias, stat.S_IFREG | 0o600, 0)),
        ("symlink", lambda: fs.symlink("source", alias)),
    ):
        try:
            create()
        except cephfs.Error as error:
            code = error.errno
        else:
            raise RuntimeError(name + " succeeded")
        after = observe()
        calls.append(dict(Operation=name, Errno=code, After=after))
        if after != before:
            raise RuntimeError(name + " changed the control state")

print(json.dumps(dict(Before=before, Calls=calls)))
`
