"""Creates a snapshot while another client watches the image for quiesce requests.

Arguments: pool, image to watch, "image" or "group", name of this image or group, name of
the snapshot, value of rbd_default_snapshot_quiesce_mode for the client that creates it.
Prints the callbacks of the watching client in their order. Both clients are in this
process. The calls go to the C library, because the Python binding has no quiesce watch and
the default mode belongs to the C functions without flags.
"""
import ctypes as c
import json
import sys
import time
from contextlib import ExitStack

pool, watched_name, target, name, snapshot, mode = map(str.encode, sys.argv[1:])

rados = c.CDLL("librados.so.2")
rbd = c.CDLL("librbd.so.1")
ptr, string, integer, handle = c.c_void_p, c.c_char_p, c.c_int, c.c_uint64
callback = c.CFUNCTYPE(None, ptr)


def bind(lib, name, result, *arguments):
    function = getattr(lib, name)
    function.restype, function.argtypes = result, arguments
    return function


create = bind(rados, "rados_create", integer, c.POINTER(ptr), string)
conf_read = bind(rados, "rados_conf_read_file", integer, ptr, string)
conf_set = bind(rados, "rados_conf_set", integer, ptr, string, string)
conf_get = bind(rados, "rados_conf_get", integer, ptr, string, string, c.c_size_t)
connect = bind(rados, "rados_connect", integer, ptr)
shutdown = bind(rados, "rados_shutdown", None, ptr)
io_create = bind(rados, "rados_ioctx_create", integer, ptr, string, c.POINTER(ptr))
io_destroy = bind(rados, "rados_ioctx_destroy", None, ptr)
open_image = bind(rbd, "rbd_open", integer, ptr, string, c.POINTER(ptr), string)
close_image = bind(rbd, "rbd_close", integer, ptr)
watch = bind(rbd, "rbd_quiesce_watch", integer, ptr, callback, callback, ptr, c.POINTER(handle))
ack = bind(rbd, "rbd_quiesce_complete", None, ptr, handle, integer)
unwatch = bind(rbd, "rbd_quiesce_unwatch", integer, ptr, handle)
snap = bind(rbd, "rbd_snap_create", integer, ptr, string)
group_snap = bind(rbd, "rbd_group_snap_create", integer, ptr, string, string)


def check(function, *args):
    rc = function(*args)
    if rc:
        raise RuntimeError((function.__name__, rc))


def client(stack, mode):
    cluster, io, image = ptr(), ptr(), ptr()
    check(create, c.byref(cluster), None)
    stack.callback(shutdown, cluster)
    check(conf_read, cluster, None)
    if mode:
        key = b"rbd_default_snapshot_quiesce_mode"
        check(conf_set, cluster, key, mode)
        value = c.create_string_buffer(64)
        check(conf_get, cluster, key, value, len(value))
        if value.value != mode:
            raise ValueError(("configured mode mismatch", mode, value.value))
    check(connect, cluster)
    check(io_create, cluster, pool, c.byref(io))
    stack.callback(io_destroy, io)
    check(open_image, io, watched_name, c.byref(image), None)
    stack.callback(check, close_image, image)
    return io, image


with ExitStack() as resources:
    # 1. Watch the image.
    _, watched = client(resources, None)
    token = handle()
    events = []

    @callback
    def quiesce(_):
        events.append("quiesce")
        ack(watched, token, 0)

    @callback
    def unquiesce(_):
        events.append("unquiesce")

    check(watch, watched, quiesce, unquiesce, None, c.byref(token))
    resources.callback(check, unwatch, watched, token)

    # 2. Create the snapshot as another client.
    with ExitStack() as caller:
        io, image = client(caller, mode)
        if target == b"group":
            check(group_snap, io, name, snapshot)
        else:
            check(snap, image, snapshot)
    # A callback that comes late counts too.
    time.sleep(1)
    seen = list(events)
print(json.dumps(seen))
