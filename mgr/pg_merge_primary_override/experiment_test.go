package pg_merge_primary_override

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The pools of setup.yaml.
const (
	// targetPool shrinks while its PG .0 has a primary override.
	targetPool = "tc-merge-target"
	// controlPool has such an override too, but keeps its PG count.
	controlPool = "tc-merge-control"
	// eligiblePool shrinks without an override.
	eligiblePool = "tc-merge-eligible"
)

// TestPGMergeWithPrimaryOverride merges the two PGs of a pool while the one that stays has a
// primary override.
func TestPGMergeWithPrimaryOverride(t *testing.T) {
	// Given three pools with objects and two clean PGs each. In the target pool and the
	// control pool a primary override gives PG .0 another primary than PG .1.
	lab := harness.Start(t)
	storeObjects(lab)
	requireNoOverrides(lab)
	target, control, eligible := openPool(lab, targetPool), openPool(lab, controlPool), openPool(lab, eligiblePool)
	plan := mergePlan{
		Source: string(target.Source), Parent: string(target.Parent), ParentOSD: overrideParent(lab, target),
		Control: string(control.Parent), ControlOSD: overrideParent(lab, control), ControlCounts: control.counts,
	}
	requireOverrides(lab, target, plan)

	// When the PG count of the target pool drops to one, and so does that of the pool without
	// an override. The latter shows how long a merge takes.
	setPGCount(lab, eligible, 1)
	setPGCount(lab, target, 1)
	waitPGCount(lab, eligible, 1)
	outcome := watchMerge(lab, target, plan)
	requireObjects(lab)

	// Then the manager has removed the override and merged the target pool. The defect is
	// reproduced if the merge does not start for two minutes, and only the removal of the
	// override by the test lets it finish.
	switch outcome {
	case mergeBlocked:
		restoreOverride(lab, target)
		waitPGCount(lab, target, 1)
		requireMerged(lab, target, plan)
		requireRestored(lab, plan, target, control)
		lab.Reproduced("the manager leaves the primary override in place, and the PGs merge only after the test has removed it")
	case mergeMerged:
		requireRestored(lab, plan, target, control)
		lab.NotReproduced()
	default:
		t.Fatalf("outcome not observed: the pool neither merged nor stayed blocked by the override: %s", outcome)
	}
}
