package rbd_group_snap_default_quiesce_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestGroupSnapDefaultQuiesce(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Minute)
	defer cancel()
	_, client := harness.NewRBDCluster(t, ctx, image)
	out := harness.ExecOutput(t, ctx, client, "python3", "-c", probe)
	t.Log(out)
	var events map[string][]string
	if err := json.Unmarshal([]byte(out), &events); err != nil {
		t.Fatal(err)
	}
	symptoms, err := judgeQuiesce(events)
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rbd_group_snap_default_quiesce", image, symptoms)
}

func judgeQuiesce(events map[string][]string) ([]string, error) {
	pair := []string{"quiesce", "unquiesce"}
	for _, key := range []string{"image-required", "group-required", "image-skip", "group-skip"} {
		seq := events[key]
		if seq == nil || (len(seq) != 0 && !slices.Equal(seq, pair)) {
			return nil, fmt.Errorf("missing or invalid callbacks for %s: %#v", key, seq)
		}
	}
	if len(events["image-required"]) == 0 || len(events["group-required"]) == 0 || len(events["image-skip"]) != 0 {
		return nil, fmt.Errorf("quiesce controls failed: %v", events)
	}
	if len(events["group-skip"]) != 0 {
		return []string{"group-skip notified watcher"}, nil
	}
	return nil, nil
}

func TestJudgeQuiesce(t *testing.T) {
	pair := []string{"quiesce", "unquiesce"}
	for _, tc := range []struct {
		key                 string
		events              []string
		reproduced, invalid bool
	}{
		{"group-skip", pair, true, false},
		{"group-skip", []string{}, false, false},
		{"group-skip", nil, false, true},
		{"image-required", []string{}, false, true},
		{"group-required", []string{}, false, true},
		{"image-skip", pair, false, true},
		{"image-skip", nil, false, true},
		{"group-skip", []string{"quiesce"}, false, true},
		{"group-skip", []string{"unquiesce", "quiesce"}, false, true},
		{"group-skip", slices.Repeat(pair, 2), false, true},
	} {
		events := map[string][]string{"image-required": pair, "group-required": pair, "image-skip": {}, "group-skip": {}}
		events[tc.key] = tc.events
		got, err := judgeQuiesce(events)
		if (err != nil) != tc.invalid || (len(got) > 0) != tc.reproduced {
			t.Errorf("%#v: %v %v", tc, got, err)
		}
	}
}

const probe = `import json
import ctypes as c
import subprocess
import sys
from contextlib import ExitStack


def run(*args):
    result = subprocess.run(args, text=True, capture_output=True, timeout=30)
    if result.returncode:
        sys.stderr.write(result.stderr)
        result.check_returncode()
    return result.stdout


pool = "snap-mode"
run("ceph", "osd", "pool", "create", pool, "1")
run("rbd", "pool", "init", pool)
run("rbd", "group", "create", pool + "/group")
run("rbd", "create", pool + "/member", "--size", "1M")
run("rbd", "group", "image", "add", pool + "/group", pool + "/member")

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
    check(io_create, cluster, pool.encode(), c.byref(io))
    stack.callback(io_destroy, io)
    check(open_image, io, b"member", c.byref(image), None)
    stack.callback(check, close_image, image)
    return io, image


with ExitStack() as resources:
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
    observations = {}
    for mode in (b"required", b"skip"):
        with ExitStack() as caller:
            io, member = client(caller, mode)
            for kind in ("image", "group"):
                name = kind + "-" + mode.decode()
                events.clear()
                if kind == "group":
                    check(group_snap, io, b"group", name.encode())
                    listing = run("rbd", "group", "snap", "list", pool + "/group")
                else:
                    check(snap, member, name.encode())
                    listing = run("rbd", "snap", "list", pool + "/member")
                if name not in listing.split():
                    raise ValueError(("snapshot absent", name, listing))
                observations[name] = list(events)
print(json.dumps(observations))
`
