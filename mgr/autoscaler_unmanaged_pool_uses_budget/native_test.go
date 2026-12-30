package autoscaler_unmanaged_pool_uses_budget_test

import (
	"context"
	"strconv"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// The budget is 192 PG copies. The pool .mgr uses three of them, and a pool with 63 PGs in
// three copies uses the other 189.
const (
	unmanaged   = "tc-unmanaged"
	pgPerOSD    = 64
	halfBudget  = 31
	wholeBudget = 63
)

// TestAutoscalerBudget reports whether the autoscaler fails when pools that it does not
// manage use its whole budget.
func TestAutoscalerBudget(t *testing.T) {
	// Given two pools without autoscaling that use half of the budget, and two bulk pools
	// with it. The autoscaler works.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "global", "mon_target_pg_per_osd", strconv.Itoa(pgPerOSD))
	lab.Exec("ceph", "config", "set", "mgr", "mgr/pg_autoscaler/sleep_interval", "5")
	waitPool(t, lab, ".mgr")
	lab.Exec("ceph", "osd", "pool", "set", ".mgr", "pg_autoscale_mode", "off")
	createPool(lab, unmanaged, halfBudget, "--autoscale-mode=off")
	createPool(lab, "tc-bulk-1", 1, "--autoscale-mode=on", "--bulk", "--target-size-ratio=0.2")
	createPool(lab, "tc-bulk-2", 1, "--autoscale-mode=on", "--bulk", "--target-size-ratio=0.4")
	requireCopies(t, lab, 3+3*halfBudget)
	if o := observe(t, lab, halfBudget); o.Status.Exit != 0 || len(o.Health) != 0 {
		t.Fatalf("control not established: the autoscaler with half of the budget: %+v", o)
	}

	// When the unmanaged pools use the whole budget.
	lab.Exec("ceph", "osd", "pool", "set", unmanaged, "pg_num", strconv.Itoa(wholeBudget))
	requireCopies(t, lab, 3*pgPerOSD)

	// Then the autoscaler of an affected version divides by zero, and the others go on.
	lab.Report(judge(observe(t, lab, wholeBudget)))
}

func createPool(lab *harness.Lab, name string, pgs int, options ...string) {
	args := []string{"ceph", "osd", "pool", "create", name, strconv.Itoa(pgs), strconv.Itoa(pgs), "replicated", "--size=3"}
	lab.Exec(append(args, options...)...)
	lab.Exec("ceph", "osd", "pool", "application", "enable", name, "rados")
}

type pool struct {
	Name   string `json:"pool_name"`
	Size   int    `json:"size"`
	Target int    `json:"pg_num_target"`
	Mode   string `json:"pg_autoscale_mode"`
}

func pools(t *testing.T, lab *harness.Lab) []pool {
	t.Helper()
	type osdMap struct {
		Pools []pool `json:"pools"`
	}
	return harness.Decode[osdMap](t, lab.Exec("ceph", "osd", "dump", "--format", "json")).Pools
}

// waitPool waits for a pool that the manager creates.
func waitPool(t *testing.T, lab *harness.Lab, name string) {
	t.Helper()
	_, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "ceph", "osd", "pool", "get", name, "size")
		return string(out), code == 0, err
	})
	if err != nil {
		t.Fatalf("condition not established: the pool %s: %v", name, err)
	}
}

// requireCopies requires that the pools without autoscaling have this number of PG copies.
func requireCopies(t *testing.T, lab *harness.Lab, want int) {
	t.Helper()
	copies, all := 0, pools(t, lab)
	for _, p := range all {
		if p.Mode == "off" {
			copies += p.Size * p.Target
		}
	}
	if copies != want {
		t.Fatalf("condition not established: %d PG copies without autoscaling, want %d: %+v", copies, want, all)
	}
}

// observe asks for the status until it fails or has the PG count of the unmanaged pool. The
// autoscaler then gets half a minute for several runs of its own, or stops.
func observe(t *testing.T, lab *harness.Lab, pgs int) observation {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(ctx context.Context) (status, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c",
			`out=$("$@" 2>/tmp/err) && echo "$out" || { code=$?; cat /tmp/err; exit $code; }`, "sh",
			"ceph", "osd", "pool", "autoscale-status", "--format", "json")
		if err != nil {
			return status{}, false, err
		}
		s, err := parseStatus(code, string(out))
		return s, s.Exit != 0 || s.Targets[unmanaged] == pgs, err
	})
	if err != nil {
		t.Fatalf("the status of the autoscaler with %d PGs: %+v: %v", pgs, last.Value, err)
	}
	o := observation{Status: last.Value}
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(2 * time.Second) {
		if o.Health, err = moduleErrors(lab.Exec("ceph", "health", "detail", "--format", "json")); err != nil {
			t.Fatal(err)
		}
		if len(o.Health) > 0 || time.Now().After(deadline) {
			break
		}
	}
	t.Logf("%d PGs: %+v", pgs, o)
	return o
}
