package autoscaler_zero_target_per_root

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAutoscalerSmallTarget runs the autoscaler while two overlapping CRUSH roots share a
// target of one PG for each OSD.
func TestAutoscalerSmallTarget(t *testing.T) {
	// Given a pool on the default root, with which the autoscaler works at a target of one PG
	// for each OSD. With a target of 100 it also works with a second pool, whose rule selects
	// the device class of all OSDs. The root of this rule has the same OSDs as the default
	// one.
	lab := harness.Start(t)
	runAutoscalerEvery5Seconds(lab)
	createPool(lab, "tc-default")
	lab.Exec("ceph", "config", "set", "global", "mon_target_pg_per_osd", "1")
	requireWorking(t, "one root with the small target", observeAutoscaler(lab))
	lab.Exec("ceph", "config", "set", "global", "mon_target_pg_per_osd", "100")
	lab.Exec("ceph", "osd", "crush", "rule", "create-replicated", "tc-class", "default", "osd", deviceClass(lab))
	createPool(lab, "tc-class", "tc-class")
	requireWorking(t, "two roots with the large target", observeAutoscaler(lab))

	// When both roots have to share the small target.
	lab.Exec("ceph", "config", "set", "global", "mon_target_pg_per_osd", "1")
	got := observeAutoscaler(lab)

	// Then the autoscaler goes on. The defect is reproduced if it stops because it divides by
	// the share of a root, which is zero.
	switch {
	case got.moduleDividedByZero() && got.commandRefusedAfterDivisionByZero():
		lab.Reproduced("a division by zero stops the autoscaler, and the manager refuses its command")
	case got.working():
		lab.NotReproduced()
	default:
		t.Fatalf("neither stopped by a division by zero nor a working autoscaler: %+v", got)
	}
}
