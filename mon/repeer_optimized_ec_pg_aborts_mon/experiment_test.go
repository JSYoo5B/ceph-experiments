package repeer_optimized_ec_pg_aborts_mon

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRepeerOptimizedEC repeers the placement group of an erasure coded pool with
// optimizations.
func TestRepeerOptimizedEC(t *testing.T) {
	// Given two EC pools, of which one has optimizations. The placement group of the other
	// one can be repeered.
	lab := harness.Start(t)
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "tc-k2m1", "k=2", "m=1", "crush-failure-domain=osd")
	lab.Exec("ceph", "osd", "pool", "create", "tc-plain", "1", "1", "erasure", "tc-k2m1")
	lab.Exec("ceph", "osd", "pool", "create", "tc-optimized", "1", "1", "erasure", "tc-k2m1")
	lab.Exec("ceph", "osd", "pool", "set", "tc-optimized", "allow_ec_optimizations", "true")
	requireWrite(lab, "tc-plain", "before")
	requireWrite(lab, "tc-optimized", "before")
	requireSucceeded(t, run(lab, "ceph", "pg", "repeer", placementGroup(lab, "tc-plain")))
	requireWrite(lab, "tc-plain", "after")
	requireAllRunning(t, readMonitors(lab))

	// When the placement group of the optimized pool is repeered.
	got := run(lab, "ceph", "pg", "repeer", placementGroup(lab, "tc-optimized"))

	// Then it is active again. The defect is reproduced if the leader of the monitors aborts,
	// because the temporary mapping of the placement group is too short. The command then
	// gets no answer, because the client also sends it to the next leader.
	mons := readMonitors(lab)
	requireNoOtherEnd(t, mons)
	switch aborted := countAborted(mons); {
	case aborted > 0 && !got.Answered:
		lab.Reproduced("monitors aborted on the temporary mapping and the command got no answer")
	case aborted == 0 && got == succeeded:
		requireWrite(lab, "tc-optimized", "after")
		lab.NotReproduced()
	default:
		t.Fatalf("%d monitors aborted, but the command has the result %+v", aborted, got)
	}
}
