"""Takes over the UUID of a client and mounts with it.

Arguments: filesystem, UUID, "true" if the OSDs are paused while the session of the reclaimer
closes, client_shutdown_timeout of the reclaimer and length of the pause in seconds. Prints
the sessions of the MDS after each step, the result of the mount and the lines about sessions
in the log of the reclaimer. The Python binding of libcephfs has neither ceph_start_reclaim
nor ceph_set_uuid, so the calls go to the C library. The handles stay until the process ends.
"""
import ctypes
import json
import os
import subprocess
import sys
import threading
import time

import cephfs

filesystem, uuid, with_pause = sys.argv[1], sys.argv[2].encode(), sys.argv[3] == "true"
shutdown_timeout, pause = sys.argv[4], float(sys.argv[5])
RECLAIM_RESET = 1
LOG = "/tmp/%s.log"

lib = ctypes.CDLL(cephfs.__file__)
handle = ctypes.c_void_p
for name, result, args in [
    ("ceph_create", ctypes.c_int, [ctypes.POINTER(handle), ctypes.c_char_p]),
    ("ceph_conf_read_file", ctypes.c_int, [handle, ctypes.c_char_p]),
    ("ceph_conf_set", ctypes.c_int, [handle, ctypes.c_char_p, ctypes.c_char_p]),
    ("ceph_init", ctypes.c_int, [handle]),
    ("ceph_select_filesystem", ctypes.c_int, [handle, ctypes.c_char_p]),
    ("ceph_set_uuid", None, [handle, ctypes.c_char_p]),
    ("ceph_start_reclaim", ctypes.c_int, [handle, ctypes.c_char_p, ctypes.c_uint]),
    ("ceph_finish_reclaim", None, [handle]),
    ("ceph_mount", ctypes.c_int, [handle, ctypes.c_char_p]),
    ("ceph_get_instance_id", ctypes.c_uint64, [handle]),
]:
    function = getattr(lib, name)
    function.restype, function.argtypes = result, args


def ceph(*args):
    done = subprocess.run(["ceph"] + list(args), capture_output=True, text=True, timeout=60)
    if done.returncode != 0:
        raise RuntimeError("ceph %s: exit %d: %s" % (" ".join(args), done.returncode, done.stderr.strip()[-400:]))
    return done.stdout


def sessions():
    found = [{"id": s["id"], "state": s["state"], "uuid": s.get("client_metadata", {}).get("uuid", "")}
             for s in json.loads(ceph("tell", "mds.%s:0" % filesystem, "session", "ls", "--format=json"))]
    return sorted(found, key=lambda s: s["id"])


def check(result, what):
    if result < 0:
        raise RuntimeError("%s: %d" % (what, result))


def new_client(name, **options):
    client = handle()
    check(lib.ceph_create(ctypes.byref(client), None), "ceph_create")
    check(lib.ceph_conf_read_file(client, b"/etc/ceph/ceph.conf"), "ceph_conf_read_file")
    options.update(client_mount_timeout="30", log_to_file="true", log_to_stderr="false",
                   log_file=LOG % name, debug_client="10")
    for option, value in options.items():
        check(lib.ceph_conf_set(client, option.encode(), value.encode()), "ceph_conf_set " + option)
    check(lib.ceph_init(client), "ceph_init")
    check(lib.ceph_select_filesystem(client, filesystem.encode()), "ceph_select_filesystem")
    return client


def session_log(name):
    keys = ("_open_mds_session", "_close_mds_session", "_closed_mds_session", "rejected us",
            "did not respond to session close", "handle_client_session", "handle_client_reclaim_reply")
    with open(LOG % name, errors="replace") as lines:
        return [line.rstrip()[:400] for line in lines if any(key in line for key in keys)]


def settled_sessions():
    """Waits up to 30 seconds until no session opens or closes any more."""
    deadline = time.monotonic() + 30
    while True:
        found = sessions()
        if time.monotonic() > deadline or not any(s["state"] in ("opening", "closing", "killing") for s in found):
            return found
        time.sleep(1)


report = {}
paused = False
try:
    # 1. A target mounts with the UUID.
    target = new_client("target")
    lib.ceph_set_uuid(target, uuid)
    check(lib.ceph_mount(target, b"/"), "mount of the target")
    report["target"] = lib.ceph_get_instance_id(target)
    report["after_target"] = sessions()

    # 2. A reclaimer resets the UUID.
    reclaimer = new_client("reclaimer", client_shutdown_timeout=shutdown_timeout)
    check(lib.ceph_start_reclaim(reclaimer, uuid, RECLAIM_RESET), "ceph_start_reclaim")
    report["reclaimer"] = lib.ceph_get_instance_id(reclaimer)
    lib.ceph_finish_reclaim(reclaimer)
    report["after_reset"] = sessions()

    # 3. The journal of the MDS stops.
    if with_pause:
        paused = True
        ceph("osd", "pause")
        report["osd_flags"] = sorted(json.loads(ceph("osd", "dump", "--format=json"))["flags_set"])

    # 4. The reclaimer adopts the UUID, which closes its session.
    start = time.monotonic()
    lib.ceph_set_uuid(reclaimer, uuid)
    report["adoption_took"] = round(time.monotonic() - start, 3)
    report["after_adoption"] = sessions()

    # 5. The reclaimer mounts. This can wait for the MDS, so it runs in a thread.
    results = []
    mount = threading.Thread(target=lambda: results.append(lib.ceph_mount(reclaimer, b"/")), daemon=True)
    mount.start()

    # 6. The journal goes on.
    if with_pause:
        mount.join(pause)
        returned = list(results)
        report["before_unpause"] = {"returned": bool(returned), "result": returned[0] if returned else None, "sessions": sessions()}
        ceph("osd", "unpause")
        paused = False

    mount.join(120)
    if not results:
        raise RuntimeError("the mount of the reclaimer did not return")
    report["mount_result"] = results[0]
    report["after_mount"] = settled_sessions()
    report["reclaimer_log"] = session_log("reclaimer")
    print(json.dumps(report), flush=True)
finally:
    if paused:
        ceph("osd", "unpause")
os._exit(0)
