package rbd_group_image_namespace_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func TestRBDGroupImageNamespace(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	_, client := harness.NewRBDCluster(t, ctx, image)
	out := harness.ExecOutput(t, ctx, client, "python3", "-c", probe)
	t.Log(out)
	var obs struct{ Add, Remove [][][]string }
	if err := json.Unmarshal([]byte(out), &obs); err != nil {
		t.Fatal(err)
	}
	add, err := judgeMembership(obs.Add, "add")
	if err != nil {
		t.Fatal(err)
	}
	remove, err := judgeMembership(obs.Remove, "remove")
	if err != nil {
		t.Fatal(err)
	}
	experiment.Report(t, "rbd_group_image_namespace/add", image, add)
	experiment.Report(t, "rbd_group_image_namespace/remove", image, remove)
}

// The named group is listed first. Remove starts with both groups full,
// so its surviving membership identifies the untouched group.
func judgeMembership(groups [][][]string, operation string) ([]string, error) {
	named := [][][]string{{{"group-ns", "selected", "flags-img"}}, {}}
	fallback := [][][]string{{}, {{"group-ns", "", "flags-img"}}}
	switch operation {
	case "remove":
		named, fallback = fallback, named
	case "add":
	default:
		return nil, fmt.Errorf("unknown operation %q", operation)
	}
	switch {
	case reflect.DeepEqual(groups, named):
		return nil, nil
	case reflect.DeepEqual(groups, fallback):
		return []string{operation + " changed only the default group"}, nil
	default:
		return nil, fmt.Errorf("unexpected membership after %s: %#v", operation, groups)
	}
}

func TestJudgeMembership(t *testing.T) {
	named := [][]string{{"group-ns", "selected", "flags-img"}}
	fallback := [][]string{{"group-ns", "", "flags-img"}}
	empty := [][]string{}
	for _, op := range []string{"add", "remove"} {
		for _, tc := range []struct {
			groups              [][][]string
			reproduced, invalid bool
		}{
			{[][][]string{named, empty}, op == "remove", false},
			{[][][]string{empty, fallback}, op == "add", false},
			{[][][]string{named, fallback}, false, true},
			{[][][]string{empty, empty}, false, true},
			{[][][]string{fallback, empty}, false, true},
			{[][][]string{nil, fallback}, false, true},
			{nil, false, true},
		} {
			got, err := judgeMembership(tc.groups, op)
			if (err != nil) != tc.invalid || (len(got) > 0) != tc.reproduced {
				t.Errorf("%s %#v: %v, %v", op, tc.groups, got, err)
			}
		}
	}
}

const probe = `import json
import subprocess
import sys

pool = "group-ns"
namespace = "selected"
selected = pool + "/" + namespace


def run(*args):
    result = subprocess.run(args, text=True, capture_output=True, timeout=30)
    if result.returncode:
        sys.stderr.write(result.stderr)
        result.check_returncode()
    return result.stdout.strip()


def members(prefix, group):
    rows = json.loads(
        run("rbd", "group", "image", "list", prefix + "/" + group, "--format", "json")
    )
    return sorted((row["pool"], row["namespace"], row["image"]) for row in rows)


def both(group):
    return members(selected, group), members(pool, group)


def require_members(group, expected):
    observed = both(group)
    if observed != expected:
        raise ValueError(("unexpected group membership", group, expected, observed))


def spec(prefix, group, operation):
    run("rbd", "group", "image", operation, prefix + "/" + group, prefix + "/" + group + "-img")


def options(operation):
    run(
        "rbd",
        "group",
        "image",
        operation,
        "--group-pool",
        pool,
        "--group-namespace",
        namespace,
        "--group",
        "flags",
        "--image-pool",
        pool,
        "--image-namespace",
        namespace,
        "--image",
        "flags-img",
    )


run("ceph", "osd", "pool", "create", pool, "1")
run("rbd", "pool", "init", pool)
run("rbd", "namespace", "create", selected)
for group in ("spec", "flags"):
    for prefix in (pool, selected):
        run("rbd", "group", "create", prefix + "/" + group)
        run("rbd", "create", prefix + "/" + group + "-img", "--size", "1M")
    require_members(group, ([], []))

spec(selected, "spec", "add")
require_members("spec", ([(pool, namespace, "spec-img")], []))
spec(selected, "spec", "remove")
require_members("spec", ([], []))

named_member = [(pool, namespace, "flags-img")]
default_member = [(pool, "", "flags-img")]
options("add")
after_add = both("flags")
# Seed both memberships, independently of the add outcome.
for prefix, existing in zip((selected, pool), after_add):
    if not existing:
        spec(prefix, "flags", "add")
require_members("flags", (named_member, default_member))
options("remove")
after_remove = both("flags")
print(json.dumps({"add": after_add, "remove": after_remove}))
`
