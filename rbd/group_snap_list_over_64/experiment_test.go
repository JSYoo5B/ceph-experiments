package group_snap_list_over_64

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestGroupSnapList lists the snapshots of a group that has more of them than an OSD reads at
// once, which is 64.
func TestGroupSnapList(t *testing.T) {
	// Given a group with 64 snapshots, which are listed right.
	lab := harness.Start(t)
	lab.Exec("rbd", "create", "--size", "4M", "tc-group/image")
	lab.Exec("rbd", "group", "create", group)
	lab.Exec("rbd", "group", "image", "add", group, "tc-group/image")
	for i := range 64 {
		createSnapshot(lab, i)
	}
	requireComplete(t, listSnapshots(lab), 64)

	// When the group gets one more snapshot.
	createSnapshot(lab, 64)
	got := listSnapshots(lab)

	// Then the list has each of the 65 snapshots once. The defect is reproduced if it has
	// more entries, but no more names.
	switch {
	case len(got) > 65 && names(got) <= 65:
		lab.Reproduced("the list of 65 group snapshots repeats entries")
	case complete(got, 65):
		lab.NotReproduced()
	default:
		t.Fatalf("the list of 65 snapshots has %d entries with %d names", len(got), names(got))
	}
}
