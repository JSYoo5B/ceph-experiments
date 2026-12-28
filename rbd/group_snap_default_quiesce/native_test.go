package group_snap_default_quiesce_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// callbacks snapshots a watched image and its group under each quiesce mode
// and prints the callbacks that each snapshot caused.
//
//go:embed callbacks.py
var callbacks string

// TestGroupSnapDefaultQuiesce reports whether rbd_group_snap_create ignores
// rbd_default_snapshot_quiesce_mode and quiesces the clients of its images.
func TestGroupSnapDefaultQuiesce(t *testing.T) {
	// Given a group with one image, which a client watches for quiesce
	// requests.
	lab := harness.Start(t)

	// When callers with the default mode "required", as the control, and
	// "skip" snapshot the image and the group without explicit flags.
	out := lab.Python(callbacks, "snap-mode", "required", "skip")
	t.Log(out)
	events := harness.Decode[map[string][]string](t, out)

	// Then an affected library still quiesces the client for the group snapshot
	// under "skip", and a fixed one does not, as for the image snapshot.
	lab.Report(judgeQuiesce(events))
}
