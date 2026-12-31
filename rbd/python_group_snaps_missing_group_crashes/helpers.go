package python_group_snaps_missing_group_crashes

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool = "tc-pool"

	// Exit codes of a shell for a program that a signal ended.
	aborted           = 128 + 6
	segmentationFault = 128 + 11
)

//go:embed list_snaps.py
var listProgram string

// listing has the exit code of the program, and how often it got an empty list and the
// exception for a missing group.
type listing struct {
	ExitCode, Empty, Missing int
}

// listSnapshots lists the snapshots of the group as often as rounds says, in one process.
func listSnapshots(lab *harness.Lab, group string, rounds int) listing {
	lab.T.Helper()
	// librbd logs every failure to the standard error, which must not mix with the result.
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "sh", "-c", `exec python3 -c "$0" "$@" 2>/dev/null`, listProgram, pool, group, strconv.Itoa(rounds))
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("%s: exit code %d: %s", group, code, out)
	got := listing{ExitCode: code}
	if code == 0 {
		if err := json.Unmarshal(out, &got); err != nil {
			lab.T.Fatal(err)
		}
	}
	return got
}

func requireEmptyLists(t *testing.T, got listing, rounds int) {
	t.Helper()
	if got != (listing{Empty: rounds}) {
		t.Fatalf("control not established: an existing group: %+v", got)
	}
}
