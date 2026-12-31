package python_group_snaps_missing_group_crashes

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestMissingGroup lists the snapshots of a group that does not exist.
func TestMissingGroup(t *testing.T) {
	// Given a pool with one group without snapshots, which a program can list 100 times.
	lab := harness.Start(t)
	lab.Exec("rbd", "group", "create", pool+"/tc-group")
	requireEmptyLists(t, listSnapshots(lab, "tc-group", 100), 100)

	// When the same program lists the snapshots of another group, which does not exist.
	got := listSnapshots(lab, "tc-missing", 100)

	// Then the program gets the exception for a missing object each time, or an empty list each
	// time from an older librbd that hides the error. The defect is reproduced if the program
	// dies.
	switch got {
	case listing{ExitCode: aborted}, listing{ExitCode: segmentationFault}:
		lab.Reproduced("the program dies with an abort or a segmentation fault")
	case listing{Missing: 100}, listing{Empty: 100}:
		lab.NotReproduced()
	default:
		t.Fatalf("a missing group: %+v", got)
	}
}
