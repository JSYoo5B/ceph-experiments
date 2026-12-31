package isa_profile_without_technique_aborts_mon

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
	// WrongTechnique tells whether the monitor refused a technique.
	WrongTechnique bool
}

// refusesTechnique tells whether the errors of the ceph command are about the technique. The
// monitor quotes the technique in its answer. If this is not text, the command cannot decode
// the answer.
func refusesTechnique(stderr string) bool {
	return strings.Contains(stderr, "is not a valid coding technique") || strings.Contains(stderr, "UnicodeDecodeError")
}

var succeeded = reply{Answered: true}

// createProfile creates an erasure code profile for the plugin isa with these values. A client
// that loses its monitor sends the command again to the next one and gets no answer once the
// quorum is lost, so the command has 45 seconds.
func createProfile(lab *harness.Lab, name string, values ...string) reply {
	lab.T.Helper()
	args := append([]string{"ceph", "osd", "erasure-code-profile", "set", name, "plugin=isa"}, values...)
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: "create a profile",
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		lab.T.Fatalf("%q: %v", args, err)
	}
	r := reply{!result.TimedOut, result.ExitCode, refusesTechnique(string(result.Stderr))}
	lab.T.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

// setDefaultProfile changes the default profile and waits until each monitor has it.
func setDefaultProfile(lab *harness.Lab, profile string) {
	lab.T.Helper()
	const option = "osd_pool_default_erasure_code_profile"
	lab.Exec("ceph", "config", "set", "mon", option, profile)
	mons, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	for _, m := range mons {
		for start := time.Now(); ; time.Sleep(time.Second) {
			value := harness.Decode[map[string]string](lab.T, lab.ExecIn(m, "ceph", "daemon", "mon."+m.DaemonName, "config", "get", option))[option]
			if value == profile {
				break
			}
			if time.Since(start) > 30*time.Second {
				lab.T.Fatalf("condition not established: mon.%s has the default profile %q", m.DaemonName, value)
			}
		}
	}
}

func requireSucceeded(t *testing.T, r reply) {
	t.Helper()
	if r != succeeded {
		t.Fatalf("control not established: the command has the result %+v", r)
	}
}

// monitor is what a monitor showed. Crash has the functions of the crash that ended it.
type monitor struct {
	Running bool
	Crash   string
}

// createCoder is the function of the plugin that reads the technique of a profile.
const createCoder = "ErasureCodePluginIsa::factory"

func (m monitor) abortedInPlugin() bool { return !m.Running && strings.Contains(m.Crash, createCoder) }

func countAborted(mons []monitor) int {
	n := 0
	for _, m := range mons {
		if m.abortedInPlugin() {
			n++
		}
	}
	return n
}

// readMonitors reads the state and the log of the three monitors. ceph-mon is the first
// process of its container, so the container stops with it. A monitor may only have ended in
// the plugin.
func readMonitors(lab *harness.Lab) []monitor {
	lab.T.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil || len(containers) != 3 {
		lab.T.Fatalf("got %d monitors, want 3: %v", len(containers), err)
	}
	var mons []monitor
	for _, c := range containers {
		state, err := c.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		logs, err := c.Logs(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			lab.T.Fatal(err)
		}
		m := monitor{Running: state.Running, Crash: crashReport(string(log))}
		lab.T.Logf("mon.%s: %+v", c.DaemonName, m)
		if !m.abortedInPlugin() && m != (monitor{Running: true}) {
			lab.T.Fatalf("mon.%s ended for another reason", c.DaemonName)
		}
		mons = append(mons, m)
	}
	return mons
}

// crashReport returns the signal and the functions of the crash that ended a daemon. It is
// empty without one.
func crashReport(log string) string {
	_, report, _ := strings.Cut(log, "*** Caught signal ")
	report, _, _ = strings.Cut(report, "NOTE: a copy of the executable")
	return strings.TrimSpace(report)
}
