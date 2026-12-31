package prometheus_rbd_pool_list_change_breaks_scrape

import (
	"context"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// sizeChanged is the error of Python for a loop over a dictionary that lost an entry.
const sizeChanged = "RuntimeError: dictionary changed size during iteration"

var writes = regexp.MustCompile(`(?m)^ceph_rbd_write_ops\{pool="([^"]*)"`)

// exportedPools returns the pools that have the metric for the writes of an image.
func exportedPools(metrics string) []string {
	var pools []string
	for _, match := range writes.FindAllStringSubmatch(metrics, -1) {
		pools = append(pools, match[1])
	}
	slices.Sort(pools)
	return slices.Compact(pools)
}

// failures are the lost collections of metrics in the log of the manager. SizeChanged has
// those with the error of the defect.
type failures struct{ All, SizeChanged int }

// countFailures reads the log of the manager.
func countFailures(log string) failures {
	return failures{strings.Count(log, "failed to collect metrics:"), strings.Count(log, sizeChanged)}
}

// writeToImage gives the image a value for the metric of its writes.
func writeToImage(lab *harness.Lab, image string) {
	lab.T.Helper()
	lab.Exec("rbd", "bench", "--io-type", "write", "--io-size", "4K", "--io-total", "1M", image)
}

// waitExported waits until the module exports the metrics of images in exactly these pools.
func waitExported(lab *harness.Lab, pools ...string) {
	lab.T.Helper()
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
		lab.T.Fatalf("condition not established: the metrics of %q: got %q, %v, %v", pools, polled.Value, err, last)
	}
	lab.T.Logf("the module exports %q after %s", polled.Value, polled.Elapsed.Round(time.Second))
}

// readFailures reads the log of the only manager.
func readFailures(lab *harness.Lab) failures {
	lab.T.Helper()
	managers, err := lab.Cluster.Managers(lab.Ctx)
	if err != nil || len(managers) != 1 {
		lab.T.Fatalf("got %d managers, want 1: %v", len(managers), err)
	}
	logs, err := managers[0].Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	f := countFailures(string(log))
	lab.T.Logf("lost collections: %+v", f)
	return f
}

func requireNoFailures(t *testing.T, f failures) {
	t.Helper()
	if f != (failures{}) {
		t.Fatalf("control not established: a longer list of pools: %+v", f)
	}
}
