package lc_max_worker_above_ten_aborts_test

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestLifecycleWorkers reports whether radosgw aborts at its start with eleven
// lifecycle workers.
func TestLifecycleWorkers(t *testing.T) {
	// Given a gateway that starts with ten workers.
	lab := harness.Start(t)
	if g := restart(t, lab, "10"); !g.serves("10") {
		t.Fatalf("control not established: a start with ten workers: %+v", g)
	}

	// When it starts with eleven.
	g := restart(t, lab, "11")

	// Then an affected gateway aborts on the name of the eleventh thread, and a
	// fixed one runs.
	lab.Report(judge(g))
}

// restart stops the gateway and starts it again with the number of workers.
// radosgw is the first process of its container, so the container stops with it.
func restart(t *testing.T, lab *harness.Lab, workers string) gateway {
	t.Helper()
	lab.Exec("ceph", "config", "set", "client", "rgw_lc_max_worker", workers)
	grace := 10 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &grace); err != nil {
		t.Fatal(err)
	}
	// The start fails if radosgw ends before it listens. The state shows this.
	startErr := lab.Gateway.Start(lab.Ctx)
	state, err := lab.Gateway.State(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	if startErr != nil && state.Running {
		t.Fatalf("the gateway runs, but did not start: %v", startErr)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	g := gateway{Running: state.Running, Assertion: failedAssertion(string(log))}
	if g.Running {
		// The socket of the process before can still be there and gives no answer.
		g.Workers = strings.TrimSpace(lab.ExecIn(lab.Gateway, "sh", "-c",
			`for s in /var/run/ceph/*.asok; do ceph --admin-daemon "$s" config get rgw_lc_max_worker 2>/dev/null || true; done`))
	}
	t.Logf("start with %s workers: %+v, exit code %d", workers, g, state.ExitCode)
	return g
}
