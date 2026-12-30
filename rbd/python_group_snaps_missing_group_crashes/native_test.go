package python_group_snaps_missing_group_crashes_test

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool   = "tc-pool"
	rounds = 100
)

//go:embed list_snaps.py
var listSnaps string

// TestMissingGroup reports whether the snapshot list of a missing group ends the process.
func TestMissingGroup(t *testing.T) {
	// Given a pool with one empty group, which has no snapshots.
	lab := harness.Start(t)
	lab.Exec("rbd", "group", "create", pool+"/tc-group")
	if o := list(t, lab, "tc-group"); o != (observation{Empty: rounds}) {
		t.Fatalf("control not established: an existing group: %+v", o)
	}

	// When a program lists the snapshots of a group that does not exist.
	o := list(t, lab, "tc-missing")

	// Then an affected version ends the program, and a fixed one raises an exception.
	lab.Report(judge(o))
}

func list(t *testing.T, lab *harness.Lab, group string) observation {
	t.Helper()
	// librbd logs every failure to the standard error, which must not mix with the result.
	code, output, err := harness.ExecCombined(lab.Ctx, lab.Client, "sh", "-c", `exec python3 -c "$0" "$@" 2>/dev/null`, listSnaps, pool, group, strconv.Itoa(rounds))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: exit status %d: %s", group, code, output)
	o := observation{Exit: code}
	if code == 0 {
		if err := json.Unmarshal([]byte(output), &o); err != nil {
			t.Fatal(err)
		}
	}
	return o
}
