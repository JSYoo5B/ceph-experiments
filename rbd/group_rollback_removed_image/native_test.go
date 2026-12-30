package group_rollback_removed_image_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed rollback.py
var rollbackProgram string

// TestGroupRollbackRemovedImage reports whether the rollback of a group overwrites an
// image that is no longer in the group.
func TestGroupRollbackRemovedImage(t *testing.T) {
	// Given a pool for two groups with snapshots.
	lab := harness.Start(t)

	// When a program rolls back one group as it was, and another one after an image was
	// removed from it.
	o := harness.Decode[observation](t, lab.Python(rollbackProgram, "tc-group"))
	t.Logf("%+v", o)

	// Then an affected version has also rolled back the removed image, and a fixed one
	// has refused the rollback.
	lab.Report(judge(o))
}
