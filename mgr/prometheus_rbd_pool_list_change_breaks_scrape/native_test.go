package prometheus_rbd_pool_list_change_breaks_scrape_test

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestPoolLeavesList reports whether the Prometheus module loses a collection of metrics
// when a pool leaves its list of RBD pools.
func TestPoolLeavesList(t *testing.T) {
	// Given the metrics of an image in one pool, and then in a second pool too. No
	// collection fails when the second pool joins the list.
	lab := harness.Start(t)
	for _, pool := range []string{kept, removed} {
		lab.Exec("rbd", "create", pool+"/image", "--size", "16M")
	}
	lab.Exec("ceph", "config", "set", "mgr", "mgr/prometheus/scrape_interval", "5")
	setPools(lab, kept)
	lab.Exec("ceph", "mgr", "module", "enable", "prometheus")
	waitPools(t, lab, kept)
	setPools(lab, kept+","+removed)
	for _, pool := range []string{kept, removed} {
		lab.Exec("rbd", "bench", "--io-type", "write", "--io-size", "4K", "--io-total", "1M", pool+"/image")
	}
	waitPools(t, lab, kept, removed)
	if f := readFailures(t, lab); f != (failures{}) {
		t.Fatalf("control not established: a longer list of pools: %+v", f)
	}

	// When the second pool leaves the list, and a later collection has only the first one.
	setPools(lab, kept)
	waitPools(t, lab, kept)

	// Then an affected module has lost a collection, and a fixed one has not.
	lab.Report(judge(readFailures(t, lab)))
}

func setPools(lab *harness.Lab, pools string) {
	lab.Exec("ceph", "config", "set", "mgr", "mgr/prometheus/rbd_stats_pools", pools)
}

// waitPools waits until the module exports the metrics of images in exactly these pools.
func waitPools(t *testing.T, lab *harness.Lab, pools ...string) {
	t.Helper()
	var last error
	polled, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(ctx context.Context) ([]string, bool, error) {
		// The module can need a moment to start, and to answer with its first metrics.
		code, out, err := harness.ExecCombined(ctx, lab.Client, "sh", "-c",
			`url=$(ceph mgr services --format json 2>/dev/null | python3 -c 'import json, sys; print(json.load(sys.stdin)["prometheus"])' 2>/dev/null) && curl -sf "${url}metrics"`)
		if last = err; err != nil || code != 0 {
			return nil, false, nil
		}
		found := exportedPools(string(out))
		return found, slices.Equal(found, pools), nil
	})
	if err != nil {
		t.Fatalf("condition not established: the metrics of %q: got %q, %v, %v", pools, polled.Value, err, last)
	}
	t.Logf("the module exports %q after %s", polled.Value, polled.Elapsed.Round(time.Second))
}

// readFailures reads the log of the only manager.
func readFailures(t *testing.T, lab *harness.Lab) failures {
	t.Helper()
	managers, err := lab.Cluster.Managers(lab.Ctx)
	if err != nil || len(managers) != 1 {
		t.Fatalf("got %d managers, want 1: %v", len(managers), err)
	}
	logs, err := managers[0].Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	f := countFailures(string(log))
	t.Logf("lost collections: %+v", f)
	return f
}
