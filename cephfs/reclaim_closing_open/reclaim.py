# The libcephfs actor of the case, driven through ctypes because the Python
# binding has no start_reclaim, finish_reclaim or set_uuid. Each flow is the
# RESET sequence of an NFS-style reclaimer: a target handle mounts with the
# flow's UUID; a fresh reclaimer handle RESETs that UUID, finishes the reclaim
# and adopts the UUID with ceph_set_uuid, which closes the reclaimer's first
# session; the reclaimer then mounts, which opens a session on the same rank
# with the UUID. The overlap flow sets the OSD pause flags before
# ceph_set_uuid, so the MDS cannot journal the close: the client gives up
# after its shutdown timeout and drops its session entry while the MDS keeps
# the session closing, and the mount's open reaches that closing session. The
# mount runs in a thread for the hold, and the flags are cleared after it.
# Session listings come from the active MDS, the client log lines from each
# reclaimer's own log. The actor prints one JSON report, clears the pause
# flags whatever happened, and leaves the handles to the process exit.
import cephfs, ctypes as C, json, os, subprocess, sys, threading, time
fsname, control_uuid, overlap_uuid = sys.argv[1], sys.argv[2], sys.argv[3]
shutdown_timeout, hold = sys.argv[4], int(sys.argv[5])
lib = C.CDLL(cephfs.__file__)
P = C.c_void_p
for name, res, args in [
    ("ceph_create", C.c_int, [C.POINTER(P), C.c_char_p]),
    ("ceph_conf_read_file", C.c_int, [P, C.c_char_p]),
    ("ceph_conf_set", C.c_int, [P, C.c_char_p, C.c_char_p]),
    ("ceph_init", C.c_int, [P]),
    ("ceph_select_filesystem", C.c_int, [P, C.c_char_p]),
    ("ceph_set_uuid", None, [P, C.c_char_p]),
    ("ceph_start_reclaim", C.c_int, [P, C.c_char_p, C.c_uint]),
    ("ceph_finish_reclaim", None, [P]),
    ("ceph_mount", C.c_int, [P, C.c_char_p]),
    ("ceph_get_instance_id", C.c_uint64, [P]),
]:
    fn = getattr(lib, name)
    fn.restype, fn.argtypes = res, args
def ceph(*args):
    r = subprocess.run(["ceph"] + list(args), capture_output=True, text=True, timeout=60)
    if r.returncode != 0:
        raise RuntimeError("ceph %s: exit %d: %s" % (" ".join(args), r.returncode, r.stderr.strip()[-400:]))
    return r.stdout
def sessions():
    found = []
    for s in json.loads(ceph("tell", "mds.%s:0" % fsname, "session", "ls", "--format=json")):
        found.append({"id": s["id"], "state": s["state"], "uuid": s.get("client_metadata", {}).get("uuid", "")})
    return sorted(found, key=lambda s: s["id"])
def check(rc, what):
    if rc < 0:
        raise RuntimeError("%s: native rc=%d" % (what, rc))
def fresh(log, extra):
    h = P()
    check(lib.ceph_create(C.byref(h), None), "ceph_create")
    check(lib.ceph_conf_read_file(h, b"/etc/ceph/ceph.conf"), "ceph_conf_read_file")
    for k, v in [("client_mount_timeout", "30"), ("log_to_file", "true"), ("log_to_stderr", "false"),
                 ("log_file", log), ("debug_client", "10")] + extra:
        check(lib.ceph_conf_set(h, k.encode(), v.encode()), "ceph_conf_set " + k)
    check(lib.ceph_init(h), "ceph_init")
    check(lib.ceph_select_filesystem(h, fsname.encode()), "ceph_select_filesystem")
    return h
def client_log(path):
    keys = ("_open_mds_session", "_close_mds_session", "_closed_mds_session", "rejected us",
            "did not respond to session close", "handle_client_session", "handle_client_reclaim_reply")
    return [line.rstrip()[:400] for line in open(path, errors="replace") if any(k in line for k in keys)]
paused = False
def flow(name, uuid, overlap):
    global paused
    f = {"uuid": uuid}
    target = fresh("/tmp/closing-open-%s-target.log" % name, [])
    lib.ceph_set_uuid(target, uuid.encode())
    check(lib.ceph_mount(target, b"/"), "target mount")
    f["target"] = lib.ceph_get_instance_id(target)
    f["target_sessions"] = sessions()
    log = "/tmp/closing-open-%s-reclaimer.log" % name
    reclaimer = fresh(log, [("client_shutdown_timeout", shutdown_timeout)])
    f["reclaim_rc"] = lib.ceph_start_reclaim(reclaimer, uuid.encode(), 1)
    f["reclaimer"] = lib.ceph_get_instance_id(reclaimer)
    check(f["reclaim_rc"], "ceph_start_reclaim")
    lib.ceph_finish_reclaim(reclaimer)
    f["reclaimed_sessions"] = sessions()
    if overlap:
        ceph("osd", "pause")
        paused = True
        f["paused_flags"] = sorted(json.loads(ceph("osd", "dump", "--format=json"))["flags_set"])
    start = time.monotonic()
    lib.ceph_set_uuid(reclaimer, uuid.encode())
    f["close_seconds"] = round(time.monotonic() - start, 3)
    f["closing_sessions"] = sessions()
    result = {}
    def mount():
        result["rc"] = lib.ceph_mount(reclaimer, b"/")
    worker = threading.Thread(target=mount, daemon=True)
    worker.start()
    if overlap:
        worker.join(hold)
        f["held"] = {"returned": "rc" in result, "rc": result.get("rc"), "sessions": sessions()}
        ceph("osd", "unpause")
        paused = False
    worker.join(120)
    if "rc" not in result:
        raise RuntimeError("%s: the reclaimer's mount did not return" % name)
    f["mount_rc"] = result["rc"]
    deadline = time.monotonic() + 30
    while True:
        f["settled_sessions"] = sessions()
        if time.monotonic() > deadline or not any(s["state"] in ("opening", "closing", "killing") for s in f["settled_sessions"]):
            break
        time.sleep(1)
    f["client_log"] = client_log(log)
    return f
try:
    report = {"control": flow("control", control_uuid, False)}
    report["overlap"] = flow("overlap", overlap_uuid, True)
    print(json.dumps(report), flush=True)
finally:
    if paused:
        ceph("osd", "unpause")
sys.stdout.flush()
os._exit(0)
