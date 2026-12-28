package schedule_remove_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// removeMalformed removes schedules with malformed arguments and prints the
// exit codes by handler.
//
//go:embed remove_malformed.py
var removeMalformed string

// TestMalformedScheduleRemoval reports whether removing an RBD schedule with
// malformed arguments succeeds when there is no schedule.
func TestMalformedScheduleRemoval(t *testing.T) {
	// Given a cluster without trash purge and mirror snapshot schedules.
	lab := harness.Start(t)
	lab.Exec("ceph", "mgr", "module", "enable", "rbd_support")

	// When "schedule remove dummy" and "schedule remove 1d dummy" run without
	// a schedule and, as the control, with one.
	codes := harness.Decode[map[string][]int](t, lab.Python(removeMalformed))
	t.Logf("exit codes: %v", codes)

	// Then an affected version accepts them without a schedule instead of
	// returning EINVAL, which it returns with one.
	lab.Report(judge(codes))
}
