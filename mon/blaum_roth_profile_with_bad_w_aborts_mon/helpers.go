package blaum_roth_profile_with_bad_w_aborts_mon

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

// createProfile creates an erasure code profile for the technique blaum_roth with this word
// size. A client that loses its monitor sends the command again to the next one and gets no
// answer once the quorum is lost, so the command has 45 seconds.
func createProfile(lab *harness.Lab, name, w string) reply {
	lab.T.Helper()
	args := []string{
		"ceph", "osd", "erasure-code-profile", "set", name,
		"plugin=jerasure", "technique=blaum_roth", "k=2", "m=2", "w=" + w,
	}
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: "create a profile",
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		lab.T.Fatalf("%q: %v", args, err)
	}
	r := reply{Answered: !result.TimedOut, ExitCode: result.ExitCode}
	lab.T.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

func requireSucceeded(t *testing.T, r reply) {
	t.Helper()
	if r != succeeded {
		t.Fatalf("control not established: the command has the result %+v", r)
	}
}

// monitor is what a monitor showed. Exception is the uncaught one that ended it.
type monitor struct {
	Running   bool
	Exception string
}

// notNumber is the exception of the conversion of a text without a number.
const notNumber = "std::invalid_argument: stoi"

func (m monitor) abortedOnConversion() bool { return !m.Running && m.Exception == notNumber }

func countAborted(mons []monitor) int {
	n := 0
	for _, m := range mons {
		if m.abortedOnConversion() {
			n++
		}
	}
	return n
}

// readMonitors reads the state and the log of the three monitors. ceph-mon is the first
// process of its container, so the container stops with it. A monitor may only have ended by
// the failed conversion.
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
		m := monitor{Running: state.Running, Exception: uncaughtException(string(log))}
		lab.T.Logf("mon.%s: %+v", c.DaemonName, m)
		if !m.abortedOnConversion() && m != (monitor{Running: true}) {
			lab.T.Fatalf("mon.%s ended for another reason", c.DaemonName)
		}
		mons = append(mons, m)
	}
	return mons
}

// uncaughtException returns the type and the text of the exception that ended a daemon. It is
// empty without one.
func uncaughtException(log string) string {
	_, after, found := strings.Cut(log, "terminate called after throwing an instance of '")
	if !found {
		return ""
	}
	name, after, _ := strings.Cut(after, "'")
	_, text, _ := strings.Cut(after, "what():")
	text, _, _ = strings.Cut(text, "\n")
	return name + ": " + strings.TrimSpace(text)
}
