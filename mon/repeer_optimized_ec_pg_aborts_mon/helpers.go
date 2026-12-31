package repeer_optimized_ec_pg_aborts_mon

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// reply is the answer to a command, if there was one.
type reply struct {
	Answered bool
	ExitCode int
}

var succeeded = reply{Answered: true}

// monitor is what a monitor showed. Crash is the report in its log, if it has
// one.
type monitor struct {
	Running bool
	Crash   string
}

func (m monitor) running() bool { return m.Running && m.Crash == "" }

// abortedOnMapping reports whether the monitor ended while it read the temporary mapping of an
// optimized pool.
func (m monitor) abortedOnMapping() bool {
	return !m.Running && strings.Contains(m.Crash, "pgtemp_undo_primaryfirst")
}

func countAborted(mons []monitor) int {
	n := 0
	for _, m := range mons {
		if m.abortedOnMapping() {
			n++
		}
	}
	return n
}

// crashReport returns the report of the signal handler with the stack. It is
// empty if the monitor did not abort.
func crashReport(log string) string {
	if i := strings.Index(log, "*** Caught signal (Aborted) **"); i >= 0 {
		return log[i:min(len(log), i+4096)]
	}
	return ""
}

// placementGroup returns the ID of the only placement group of pool.
func placementGroup(lab *harness.Lab, pool string) string {
	lab.T.Helper()
	groups := harness.Decode[struct {
		Stats []struct {
			ID string `json:"pgid"`
		} `json:"pg_stats"`
	}](lab.T, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Stats
	if len(groups) != 1 {
		lab.T.Fatalf("%s has %d placement groups, want 1", pool, len(groups))
	}
	return groups[0].ID
}

// run runs a command that may lose its monitor. A client sends it again to the
// next one and gets no answer once the quorum is lost, so the command has 45 seconds.
func run(lab *harness.Lab, args ...string) reply {
	lab.T.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: args[1],
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		lab.T.Fatalf("%q: %v", args, err)
	}
	r := reply{Answered: !result.TimedOut, ExitCode: result.ExitCode}
	lab.T.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

// readMonitors reads the state and the log of the three monitors. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(lab *harness.Lab) []monitor {
	lab.T.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil || len(containers) != 3 {
		lab.T.Fatalf("got %d monitors, want 3: %v", len(containers), err)
	}
	var mons []monitor
	for _, m := range containers {
		state, err := m.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		logs, err := m.Logs(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			lab.T.Fatal(err)
		}
		mon := monitor{Running: state.Running, Crash: crashReport(string(log))}
		lab.T.Logf("mon.%s: %+v", m.DaemonName, mon)
		mons = append(mons, mon)
	}
	return mons
}

// requireWrite requires that pool takes an object, which needs an active placement
// group.
func requireWrite(lab *harness.Lab, pool, object string) {
	lab.T.Helper()
	if r := run(lab, "rados", "--pool", pool, "put", object, "/etc/os-release"); r != succeeded {
		lab.T.Fatalf("a write to %s: %+v", pool, r)
	}
}

func requireSucceeded(t *testing.T, r reply) {
	t.Helper()
	if r != succeeded {
		t.Fatalf("control not established: repeering without optimizations: %+v", r)
	}
}

func requireAllRunning(t *testing.T, mons []monitor) {
	t.Helper()
	for _, m := range mons {
		if !m.running() {
			t.Fatalf("control not established: a monitor ended after repeering without optimizations: %+v", m)
		}
	}
}

// requireNoOtherEnd requires that each monitor runs or has aborted on the mapping.
func requireNoOtherEnd(t *testing.T, mons []monitor) {
	t.Helper()
	for _, m := range mons {
		if !m.running() && !m.abortedOnMapping() {
			t.Fatalf("a monitor ended for another reason: %+v", m)
		}
	}
}
