package lc_max_worker_above_ten_aborts

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// gateway is what the gateway showed after its start.
type gateway struct {
	Running bool
	// Workers is the answer of the running gateway about rgw_lc_max_worker.
	Workers string
	// Assertion is the first failed assertion in the log, if it has one.
	Assertion string
}

// runsWith reports whether the gateway runs with the number of workers.
func (g gateway) runsWith(workers string) bool {
	return g.Running && g.Assertion == "" && strings.Contains(g.Workers, `"`+workers+`"`)
}

func setWorkers(lab *harness.Lab, workers string) {
	lab.T.Helper()
	lab.Exec("ceph", "config", "set", "client", "rgw_lc_max_worker", workers)
}

// restartGateway stops the gateway and starts it again. radosgw is the first process of its
// container, so the container stops with it.
func restartGateway(lab *harness.Lab) gateway {
	lab.T.Helper()
	grace := 10 * time.Second
	if err := lab.Gateway.Stop(lab.Ctx, &grace); err != nil {
		lab.T.Fatal(err)
	}
	// The start fails if radosgw ends before it listens. The state shows this.
	startErr := lab.Gateway.Start(lab.Ctx)
	state, err := lab.Gateway.State(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	if startErr != nil && state.Running {
		lab.T.Fatalf("the gateway runs, but did not start: %v", startErr)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	g := gateway{Running: state.Running, Assertion: failedAssertion(string(log))}
	if g.Running {
		// The socket of the process before can still be there and gives no answer.
		g.Workers = strings.TrimSpace(lab.ExecIn(lab.Gateway, "sh", "-c",
			`for s in /var/run/ceph/*.asok; do ceph --admin-daemon "$s" config get rgw_lc_max_worker 2>/dev/null || true; done`))
	}
	lab.T.Logf("gateway after its start: %+v, exit code %d", g, state.ExitCode)
	return g
}

// failedAssertion returns the function and the condition of the first failed
// assertion in the log of a daemon. It is empty without one.
func failedAssertion(log string) string {
	lines := strings.Split(log, "\n")
	for i, line := range lines {
		if _, condition, found := strings.Cut(line, "FAILED ceph_assert("); found {
			function := ""
			if i > 0 {
				_, function, _ = strings.Cut(lines[i-1], "In function '")
				function, _, _ = strings.Cut(function, "'")
			}
			return function + ": " + strings.TrimSuffix(strings.TrimSpace(condition), ")")
		}
	}
	return ""
}

func requireRunning(t *testing.T, g gateway, workers string) {
	t.Helper()
	if !g.runsWith(workers) {
		t.Fatalf("control not established: the gateway does not run with %s workers: %+v", workers, g)
	}
}
