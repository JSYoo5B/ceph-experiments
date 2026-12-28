import concurrent.futures
import json
import subprocess
import threading
import time
import rados
import rbd


def run(*args):
    return subprocess.check_output(args, text=True, timeout=60).strip()


meta, data, control = "rbd-meta", "rbd-data", "rbd-control"
for pool in (meta, control):
    run("rbd", "pool", "init", pool)
run("ceph", "osd", "erasure-code-profile", "set", "probe", "k=2", "m=1", "crush-failure-domain=osd")
run("ceph", "osd", "pool", "create", data, "4", "4", "erasure", "probe")
run("ceph", "osd", "pool", "set", data, "allow_ec_overwrites", "true")
run("ceph", "osd", "pool", "application", "enable", data, "rbd")
run("rbd", "create", meta + "/striped", "--data-pool", data, "--size", "8M")
run("rbd", "create", control + "/replicated", "--size", "8M")
info = json.loads(run("rbd", "info", meta + "/striped", "--format", "json"))
if info["data_pool"] != data:
    raise RuntimeError(("image data pool mismatch", info))


def sample(pool):
    if pool == data:
        # iostat retries an empty initial result forever. Read the manager
        # reply used by that CLI to distinguish an empty report from a timeout.
        reply = json.loads(
            run("ceph", "rbd", "perf", "image", "stats", data, "write_ops", "--format", "json")
        )
        if not isinstance(reply["stats"], list) or any(not row for row in reply["stats"]):
            raise ValueError(reply)
        index = reply["stat_descriptors"].index("write_ops")
        rows = []
        for row in reply["stats"]:
            for key, values in row.items():
                pool_id, name = key.split("/", 1)
                rows.append(
                    dict(
                        pool=reply["pool_descriptors"][pool_id],
                        image=name,
                        pool_namespace="",
                        write_ops=values[index],
                    )
                )
        return rows
    cmd = ["rbd", "perf", "image", "iostat", "--format", "json", "--iterations", "1"]
    if pool:
        cmd.extend(["--pool", pool])
    return json.loads(run(*cmd))


stop = threading.Event()


def write(pool, name):
    with (
        rados.Rados(conffile="") as cluster,
        cluster.open_ioctx(pool) as io,
        rbd.Image(io, name) as image,
    ):
        offset = 0
        while not stop.is_set():
            image.write(b"x" * 4096, offset)
            image.flush()
            offset = (offset + 4096) % (8 * 1024 * 1024)
            stop.wait(0.05)


def active(row):
    return row["write_ops"] > 0 and row["pool_namespace"] == ""


def identity(row):
    return row["pool"], row["image"]


with concurrent.futures.ThreadPoolExecutor(max_workers=5) as workers:
    writers = [workers.submit(write, meta, "striped"), workers.submit(write, control, "replicated")]
    try:
        seen = []
        until = time.monotonic() + 130
        while time.monotonic() < until:
            global_rows, replicated_rows, ec_rows = list(workers.map(sample, ("", control, data)))
            for writer in writers:
                if writer.done():
                    writer.result()
            global_ids = {identity(row) for row in global_rows if active(row)}
            replicated_ids = {identity(row) for row in replicated_rows if active(row)}
            ec_ids = {identity(row) for row in ec_rows if active(row)}
            if (
                (meta, "striped") in global_ids
                and (control, "replicated") in global_ids
                and (control, "replicated") in replicated_ids
            ):
                if {identity(row) for row in ec_rows} - {(meta, "striped")}:
                    raise ValueError(ec_rows)
                if ec_rows and not ec_ids:
                    seen.clear()
                    time.sleep(6)
                    continue
                seen.append({"global": global_rows, "control": replicated_rows, "data": ec_rows})
                if len(seen) >= 3 and len({bool(s["data"]) for s in seen[-3:]}) == 1:
                    break
            else:
                seen.clear()
            time.sleep(6)
        else:
            raise RuntimeError(
                ("controls or consecutive samples missing", global_rows, replicated_rows, ec_rows)
            )
        cli = None
        if seen[-1]["data"]:
            cli = json.loads(
                run(
                    "rbd",
                    "perf",
                    "image",
                    "iostat",
                    "--pool",
                    data,
                    "--format",
                    "json",
                    "--iterations",
                    "1",
                )
            )
        print(json.dumps(dict(samples=seen[-3:], cli=cli)), flush=True)
    finally:
        stop.set()
        for writer in writers:
            writer.result()
