package rbd_group_snap_late_complete_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestRBDGroupSnapshotLateCompleteAfterRemoval(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	_, client := harness.NewRBDCluster(t, ctx, image)
	out := harness.ExecOutput(t, ctx, client, "python3", "-c", probe)
	t.Log(out)
	var obs observation
	if err := json.Unmarshal([]byte(out), &obs); err != nil {
		t.Fatal(err)
	}
	symptoms, err := judge(obs)
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rbd_group_snap_late_complete", image, symptoms)
}

// Listing entries have already been matched to the original IDs and
// complete states. The maps contain every key and value of the header.
type observation struct {
	Return, Exit                    *int
	Removed, After                  map[string]string
	VictimID, HealthyID, Payload    string
	Listed, Members, ControlMembers []string
}

func judge(o observation) ([]string, error) {
	if o.Return == nil || o.Exit == nil || o.VictimID == "" || o.HealthyID == "" || o.Payload == "" {
		return nil, fmt.Errorf("missing update or snapshot data")
	}
	if !slices.Equal(o.Members, []string{"healthy"}) || !slices.Equal(o.ControlMembers, []string{"healthy"}) {
		return nil, fmt.Errorf("unexpected member snapshots: late=%v control=%v", o.Members, o.ControlMembers)
	}
	if o.Removed["snapshot_"+o.HealthyID] == "" || o.Removed["snap_order_"+o.HealthyID] == "" {
		return nil, fmt.Errorf("incomplete observation: %+v", o)
	}
	key := "snapshot_" + o.VictimID
	_, record := o.Removed[key]
	_, order := o.Removed["snap_order_"+o.VictimID]
	if record || order {
		return nil, fmt.Errorf("victim still present after removal")
	}
	if *o.Return != 0 && *o.Return != -22 {
		return nil, fmt.Errorf("late update returned %d", *o.Return)
	}
	if *o.Exit == 0 && slices.Equal(o.Listed, []string{"healthy"}) && maps.Equal(o.After, o.Removed) {
		return nil, nil
	}
	orphan := maps.Clone(o.Removed)
	orphan[key] = o.Payload
	if *o.Return == 0 && maps.Equal(o.After, orphan) {
		if *o.Exit == 22 && o.Listed == nil {
			return []string{"listing rejected the orphan record with EINVAL"}, nil
		}
		if *o.Exit == 0 && (slices.Equal(o.Listed, []string{"healthy", "victim"}) || slices.Equal(o.Listed, []string{"victim", "healthy"})) {
			return []string{"removed snapshot listed again without its order entry"}, nil
		}
	}
	return nil, fmt.Errorf("inconsistent late update or failed listing: return=%d exit=%d observation=%+v", *o.Return, *o.Exit, o)
}

const probe = `import json
import rados
import struct
import subprocess

pool = "group-snap"


def run(*args):
    return subprocess.run(args, capture_output=True, text=True, timeout=30, check=True).stdout


def require(ok, *details):
    if not ok:
        raise ValueError(details)


def text(buf, offset):
    length, = struct.unpack_from("<I", buf, offset)
    end = offset + 4 + length
    require(end <= len(buf), "short field", offset, length)
    return buf[offset + 4:end].decode(), end


def omap(oid):
    with rados.ReadOpCtx() as op:
        entries, _ = io.get_omap_vals(op, "", "", 1000)
        io.operate_read_op(op, oid)
        values = dict(entries)
        require(len(values) < 1000, "possibly truncated header")
        return values


def update(oid, value):
    try:
        rc, _ = io.execute(oid, "rbd", "group_snap_set", value)
        return rc
    except rados.Error as error:
        require(error.errno, "missing errno", error)
        return -abs(error.errno)


def listing(group):
    result = subprocess.run(["rbd", "group", "snap", "ls", pool + "/" + group,
                             "--format", "json"], capture_output=True, text=True, timeout=30)
    if result.returncode:
        return result.returncode, None
    names = []
    for row in json.loads(result.stdout):
        name = row["snapshot"]
        require(row["state"] == "complete" and row["id"] == ids[group][name], row)
        names.append(name)
    return 0, names


def member_snapshots(group):
    rows = json.loads(run("rbd", "snap", "ls", "--all", "--format", "json",
                          pool + "/" + group + "-image"))
    require(isinstance(rows, list), rows)
    names = []
    for row in rows:
        ns = row["namespace"]
        require(ns["pool"] == pool and ns["group"] == group, ns)
        names.append(ns["group snap"])
    return sorted(names)


def encoded(values):
    return {k: v.hex() for k, v in values.items()}


run("ceph", "osd", "pool", "create", pool, "1")
run("rbd", "pool", "init", pool)
groups = ("late", "control")
both = ["healthy", "victim"]
ids, objects, removed = {}, {}, {}
with rados.Rados(conffile="/etc/ceph/ceph.conf",
                 conf={"rados_osd_op_timeout": "30", "rados_mon_op_timeout": "30"}) as cluster, cluster.open_ioctx(pool) as io:
    for group in groups:
        spec = pool + "/" + group
        run("rbd", "create", "--size", "4M", "--image-feature", "layering", spec + "-image")
        run("rbd", "group", "create", spec)
        run("rbd", "group", "image", "add", spec, spec + "-image")
        for name in both:
            run("rbd", "group", "snap", "create", spec + "@" + name)

        ident, _ = text(omap("rbd_group_directory")["name_" + group], 0)
        oid = objects[group] = "rbd_group_header." + ident
        header = omap(oid)
        ids[group] = {}
        for key, value in header.items():
            if not key.startswith("snapshot_"):
                continue
            # Six-byte encoding header, two length-prefixed strings, then state.
            sid, offset = text(value, 6)
            name, offset = text(value, offset)
            require(sid and key == "snapshot_" + sid and value[offset] == 1, key, name)
            require(name not in ids[group] and header["snap_order_" + sid], name)
            ids[group][name] = sid
            if group == "late" and name == "healthy":
                healthy = value
                incomplete = value[:offset] + b"\x00" + value[offset + 1:]
        require(sorted(ids[group]) == both and listing(group) == (0, both), group, header)
        require(member_snapshots(group) == both, group, "initial member snapshots")

        if group == "late":
            for value, expected in [(healthy, 0), (incomplete, -17)]:
                rc = update(oid, value)
                require(rc == expected and omap(oid) == header and listing(group) == (0, both),
                        "existing record control", rc)

        victim = ids[group]["victim"]
        expected = header.copy()
        record = expected.pop("snapshot_" + victim)
        expected.pop("snap_order_" + victim)
        if group == "late":
            payload = record
        run("rbd", "group", "snap", "rm", spec + "@victim")
        removed[group] = omap(oid)
        require(removed[group] == expected and listing(group) == (0, ["healthy"]),
                "removal", group, removed[group], expected)
        require(member_snapshots(group) == ["healthy"], group, "member removal")

    rc = update(objects["late"], payload)
    after = omap(objects["late"])
    require(omap(objects["control"]) == removed["control"] and
            listing("control") == (0, ["healthy"]), "control changed")
    status, names = listing("late")
    print(json.dumps(dict(Return=rc, Exit=status, Removed=encoded(removed["late"]),
                          Members=member_snapshots("late"), ControlMembers=member_snapshots("control"),
                          After=encoded(after), VictimID=ids["late"]["victim"],
                          HealthyID=ids["late"]["healthy"], Payload=payload.hex(), Listed=names)))
`
