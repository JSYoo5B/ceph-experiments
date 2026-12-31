"""Reads "mds_requests" from the admin socket of a client that waits for two locks.

Argument: filesystem. Prints the inode and the transaction ID of each lock request in the
reply, decoded with every member of an object and as usual. Both clients are in this process,
because their locks and sockets end with it. Any lock that is not taken, refused or released
as expected ends the program with an error.
"""
import errno
import fcntl
import json
import os
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from contextlib import ExitStack
from pathlib import Path
from tempfile import TemporaryDirectory

import cephfs


def mount(stack, socket):
    fs = cephfs.LibCephFS(conffile="/etc/ceph/ceph.conf")
    fs.conf_set("admin_socket", str(socket))
    fs.conf_set("client_mount_timeout", "30")
    fs.mount(filesystem_name=sys.argv[1].encode())
    stack.callback(fs.shutdown)
    return fs


def dump(socket):
    return subprocess.check_output(
        ["ceph", "--admin-daemon", str(socket), "mds_requests"], timeout=10,
    ).decode()


class Members(list):
    """An object as a list of its members, which can have the same key."""


def every_member(raw):
    return json.loads(raw, object_pairs_hook=Members)


def requests(node):
    """Yields the lock requests anywhere below a node of the reply."""
    if isinstance(node, (Members, dict)):
        fields = dict(node)
        if fields.get("op") == "setfilelock":
            yield int(fields["ino"], 0), fields["tid"]
        children = (v for k, v in node) if isinstance(node, Members) else node.values()
    elif isinstance(node, list):
        children = node
    else:
        return
    for child in children:
        yield from requests(child)


def wait_for_requests(socket, inodes):
    """Returns the first reply with one request for each of the two inodes."""
    deadline = time.monotonic() + 30
    while time.monotonic() < deadline:
        raw = dump(socket)
        seen = list(requests(every_member(raw)))
        if (len(seen) == len(inodes) == 2 and {ino for ino, tid in seen} == inodes
                and len({tid for ino, tid in seen}) == 2):
            return raw
        time.sleep(0.2)
    raise RuntimeError("two identifiable requests did not reach the client dump: " + raw)


def require_no_requests(socket):
    raw = dump(socket)
    if list(requests(every_member(raw))):
        raise RuntimeError("the waiter has a lock request before or after its locks: " + raw)
    return raw


with TemporaryDirectory() as run, ExitStack() as stack:
    # 1. A holder and a waiter mount the filesystem. The waiter has no lock request.
    socket = Path(run, "waiter.asok")
    holder = mount(stack, Path(run, "holder.asok"))
    waiter = mount(stack, socket)
    if holder.get_instance_id() == waiter.get_instance_id():
        raise RuntimeError("holder and waiter share a client identity")
    before = require_no_requests(socket)

    # 2. The holder locks two files. The waiter cannot take the locks without waiting.
    files = []
    for i in range(2):
        path = ("/mds-requests-%d" % i).encode()
        holder_fd = holder.open(path, os.O_CREAT | os.O_EXCL | os.O_RDWR, 0o600)
        stack.callback(holder.unlink, path)
        stack.callback(holder.close, holder_fd)
        fd = waiter.open(path, os.O_RDWR, 0)
        stack.callback(waiter.close, fd)
        holder.flock(holder_fd, fcntl.LOCK_EX, 10 + i)
        try:
            waiter.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB, 20 + i)
        except cephfs.Error as error:
            if error.errno not in (errno.EACCES, errno.EAGAIN):
                raise
        else:
            raise RuntimeError("the waiter got a lock that the holder has")
        files.append((holder_fd, fd, holder.stat(path).st_ino))

    with ThreadPoolExecutor(max_workers=2) as pool, ExitStack() as locks:
        # 3. The waiter asks for both locks at once and has to wait.
        waiting = []
        for i, (holder_fd, fd, inode) in enumerate(files):
            locks.callback(holder.flock, holder_fd, fcntl.LOCK_UN, 10 + i)
            waiting.append(pool.submit(waiter.flock, fd, fcntl.LOCK_EX, 20 + i))

        # 4. The reply has both requests. It is decoded in both ways.
        raw = wait_for_requests(socket, {inode for holder_fd, fd, inode in files})
        result = {"every_member": sorted(set(requests(every_member(raw)))),
                  "as_usual": sorted(set(requests(json.loads(raw))))}
        if any(future.done() for future in waiting):
            raise RuntimeError("the waiter got a lock before its release")

        # 5. The holder releases one lock after the other, and the waiter gets this one.
        for i, (holder_fd, fd, inode) in enumerate(files):
            holder.flock(holder_fd, fcntl.LOCK_UN, 10 + i)
            waiting[i].result(timeout=15)
            if i == 0 and waiting[1].done():
                raise RuntimeError("the waiter got the second lock while the holder had it")
            waiter.flock(fd, fcntl.LOCK_UN, 20 + i)
        locks.pop_all()
    result.update(raw=raw, before=before, after=require_no_requests(socket))

print(json.dumps(result))
