package group_snap_late_complete_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// lateComplete saves the COMPLETE record of a group snapshot, removes the
// snapshot, submits the record again and prints the group before and after.
//
//go:embed late_complete.py
var lateComplete string

// TestRBDGroupSnapshotLateCompleteAfterRemoval reports whether a COMPLETE
// update that arrives after the removal of its group snapshot restores the
// record of the snapshot.
func TestRBDGroupSnapshotLateCompleteAfterRemoval(t *testing.T) {
	// Given two groups, each with an image and the complete snapshots
	// "healthy" and "victim".
	lab := harness.Start(t)

	// When "victim" is removed from both groups and its saved COMPLETE record
	// is then submitted to one of them. The other group is the control.
	out := lab.Python(lateComplete)
	t.Log(out)
	late := harness.Decode[observation](t, out)

	// Then an affected OSD stores the record again without its order entry,
	// and a fixed one leaves the group with "healthy" only.
	lab.Report(judge(late))
}
