package prometheus_rbd_pool_list_change_breaks_scrape

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestPoolLeavesList takes a pool from the list of RBD pools whose metrics the Prometheus
// module of the manager collects.
func TestPoolLeavesList(t *testing.T) {
	// Given two pools with an image each, and a module that collects metrics every five
	// seconds. Its list has one pool first. Then the other one joins it, which makes no
	// collection fail.
	lab := harness.Start(t)
	lab.Exec("rbd", "create", "tc-kept/image", "--size", "16M")
	lab.Exec("rbd", "create", "tc-removed/image", "--size", "16M")
	lab.Exec("ceph", "config", "set", "mgr", "mgr/prometheus/scrape_interval", "5")
	lab.Exec("ceph", "config", "set", "mgr", "mgr/prometheus/rbd_stats_pools", "tc-kept")
	lab.Exec("ceph", "mgr", "module", "enable", "prometheus")
	waitExported(lab, "tc-kept")
	lab.Exec("ceph", "config", "set", "mgr", "mgr/prometheus/rbd_stats_pools", "tc-kept,tc-removed")
	writeToImage(lab, "tc-kept/image")
	writeToImage(lab, "tc-removed/image")
	waitExported(lab, "tc-kept", "tc-removed")
	requireNoFailures(t, readFailures(lab))

	// When the second pool leaves the list, and a later collection has only the first one.
	lab.Exec("ceph", "config", "set", "mgr", "mgr/prometheus/rbd_stats_pools", "tc-kept")
	waitExported(lab, "tc-kept")

	// Then no collection has failed. The defect is reproduced if the module has lost one,
	// because it removed the pool from a dictionary in a loop over it.
	switch got := readFailures(lab); got {
	case failures{All: 1, SizeChanged: 1}:
		lab.Reproduced("a collection of metrics fails because the list of RBD pools changes in a loop over it")
	case failures{}:
		lab.NotReproduced()
	default:
		t.Fatalf("the collections failed in another way: %+v", got)
	}
}
