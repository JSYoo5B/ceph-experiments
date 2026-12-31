package autoscaler_unmanaged_pool_uses_budget

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAutoscalerBudget runs the autoscaler while the pools that it does not manage use half
// of its budget, and then all of it.
func TestAutoscalerBudget(t *testing.T) {
	// Given a budget of 192 PG copies, 64 for each of the three OSDs, and two bulk pools with
	// autoscaling. The pools without it use half of the budget: .mgr has one PG and
	// tc-unmanaged 31, in three copies each. The autoscaler works.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "global", "mon_target_pg_per_osd", "64")
	lab.Exec("ceph", "config", "set", "mgr", "mgr/pg_autoscaler/sleep_interval", "5")
	waitPool(lab, ".mgr")
	lab.Exec("ceph", "osd", "pool", "set", ".mgr", "pg_autoscale_mode", "off")
	createPool(lab, "tc-unmanaged", "31", "--autoscale-mode=off")
	createPool(lab, "tc-bulk-1", "1", "--autoscale-mode=on", "--bulk", "--target-size-ratio=0.2")
	createPool(lab, "tc-bulk-2", "1", "--autoscale-mode=on", "--bulk", "--target-size-ratio=0.4")
	requireUnmanagedCopies(lab, 3*(1+31))
	requireWorking(t, observeAutoscaler(lab, "tc-unmanaged", 31))

	// When tc-unmanaged grows to 63 PGs, so that the pools without autoscaling use the whole
	// budget.
	lab.Exec("ceph", "osd", "pool", "set", "tc-unmanaged", "pg_num", "63")
	requireUnmanagedCopies(lab, 3*(1+63))
	got := observeAutoscaler(lab, "tc-unmanaged", 63)

	// Then the autoscaler goes on. The defect is reproduced if it divides by the budget that
	// is left, zero, in its own run and in its command.
	switch {
	case got.commandDividedByZero() && got.moduleDividedByZero():
		lab.Reproduced("a division by zero stops the autoscaler and makes ceph osd pool autoscale-status fail")
	case got.working() && got.Targets["tc-unmanaged"] == 63:
		lab.NotReproduced()
	default:
		t.Fatalf("neither the division by zero nor a working autoscaler: %+v", got)
	}
}
