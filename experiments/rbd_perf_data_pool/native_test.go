package rbd_perf_data_pool_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestRBDPerfDataPool(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Minute)
	defer cancel()
	client := harness.NewRBDAdminClient(t, ctx, image, 3)
	out := harness.ExecOutput(t, ctx, client, "python3", "-c", probe)
	t.Log(out)
	var got observation
	// Container exec multiplexes diagnostic stderr with the probe's stdout.
	for line := range strings.Lines(out) {
		if payload, ok := strings.CutPrefix(line, "SAMPLES "); ok {
			if got.Samples != nil {
				t.Fatal("duplicate observation")
			}
			if err := json.Unmarshal([]byte(payload), &got); err != nil {
				t.Fatal(err)
			}
		}
	}
	symptoms, err := judge(got)
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rbd_perf_data_pool", image, symptoms)
}

type row struct {
	Pool      string
	Image     string
	Namespace *string `json:"pool_namespace"`
	Writes    float64 `json:"write_ops"`
}

type sample struct{ Global, Control, Data []row }
type observation struct {
	Samples []sample
	CLI     []row
}

func active(rows []row, pool, name string) bool {
	for _, r := range rows {
		if r.Pool == pool && r.Image == name && r.Namespace != nil && *r.Namespace == "" && r.Writes > 0 {
			return true
		}
	}
	return false
}

func judge(o observation) ([]string, error) {
	if len(o.Samples) != 3 {
		return nil, fmt.Errorf("need three consecutive samples")
	}
	const meta = "rbd-meta"
	for i, s := range o.Samples {
		if !active(s.Global, meta, "striped") || !active(s.Global, "rbd-control", "replicated") || len(s.Control) != 1 || !active(s.Control, "rbd-control", "replicated") {
			return nil, fmt.Errorf("sample %d: missing or inconsistent write controls", i)
		}
		if s.Data == nil || len(s.Data) != len(o.Samples[0].Data) || len(s.Data) > 1 || len(s.Data) == 1 && !active(s.Data, meta, "striped") {
			return nil, fmt.Errorf("sample %d: invalid or inconsistent EC reply", i)
		}
	}
	if len(o.Samples[0].Data) == 0 {
		if o.CLI != nil {
			return nil, fmt.Errorf("unexpected CLI observation with empty stats")
		}
		return []string{"active image absent under its data-pool filter"}, nil
	}
	if len(o.CLI) != 1 || !active(o.CLI, meta, "striped") {
		return nil, fmt.Errorf("filtered CLI did not confirm active metadata identity")
	}
	return nil, nil
}

const probe = `import concurrent.futures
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
    run("ceph", "osd", "pool", "create", pool, "4")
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
        print("SAMPLES", json.dumps(dict(samples=seen[-3:], cli=cli)), flush=True)
    finally:
        stop.set()
        for writer in writers:
            writer.result()
`
