package stretch_bad_mon_location_abort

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

// abortedOnName reports whether the monitor ended because CRUSH does not have a name.
func (m monitor) abortedOnName() bool {
	return !m.Running && strings.Contains(m.Crash, "name_exists(bucket_name)")
}

func countAborted(mons []monitor) int {
	n := 0
	for _, m := range mons {
		if m.abortedOnName() {
			n++
		}
	}
	return n
}

// crashReport returns the failed assertion that ended a monitor. It is empty if
// log does not end in an abort.
func crashReport(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	return strings.TrimSuffix(strings.TrimSpace(condition), ")")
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

// waitElections waits 90 seconds for the elections that follow a new monitor, or until two
// monitors ended. The map then has seven monitors, of which five run, so the quorum of
// four is lost with the second one. The others can still answer for a moment after
// this, so it waits another 30 seconds.
func waitElections(lab *harness.Lab) {
	lab.T.Helper()
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		if countEnded(lab) >= 2 {
			time.Sleep(30 * time.Second)
			return
		}
	}
}

// countEnded counts the monitors whose container stopped.
func countEnded(lab *harness.Lab) int {
	lab.T.Helper()
	n := 0
	for _, m := range monitors(lab) {
		state, err := m.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		if !state.Running {
			n++
		}
	}
	return n
}

// monitors returns the five monitors that have a container.
func monitors(lab *harness.Lab) []*ceph.MonitorContainer {
	lab.T.Helper()
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil || len(containers) != 5 {
		lab.T.Fatalf("got %d monitors, want 5: %v", len(containers), err)
	}
	return containers
}

// readMonitors reads the state and the log of every monitor. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(lab *harness.Lab) []monitor {
	lab.T.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	var mons []monitor
	for _, m := range monitors(lab) {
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

func requireSucceeded(t *testing.T, r reply) {
	t.Helper()
	if r != succeeded {
		t.Fatalf("control not established: a new monitor in a known datacenter, or the status after it: %+v", r)
	}
}

func requireAllRunning(t *testing.T, mons []monitor) {
	t.Helper()
	for _, m := range mons {
		if !m.running() {
			t.Fatalf("control not established: a monitor ended after a new one in a known datacenter: %+v", m)
		}
	}
}

// requireNotRefused requires that the monitor was added, as far as there is an answer.
func requireNotRefused(t *testing.T, added reply) {
	t.Helper()
	if added.Answered && added != succeeded {
		t.Fatalf("condition not established: the monitor was not added: %+v", added)
	}
}

// requireNoOtherEnd requires that each monitor runs or has aborted on the name.
func requireNoOtherEnd(t *testing.T, mons []monitor) {
	t.Helper()
	for _, m := range mons {
		if !m.running() && !m.abortedOnName() {
			t.Fatalf("a monitor ended for another reason: %+v", m)
		}
	}
}
