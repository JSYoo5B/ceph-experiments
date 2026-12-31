package limited_client_aborts_mon_when_default_fs_hidden

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// monitor is what a monitor showed. Exception is the uncaught one that ended it.
type monitor struct {
	Running   bool
	Exception string
}

// missingKey is the exception of a lookup in a map without the key.
const missingKey = "std::out_of_range: map::at"

func (m monitor) abortedOnLookup() bool {
	return !m.Running && strings.HasPrefix(m.Exception, missingKey)
}

func countAborted(mons []monitor) int {
	n := 0
	for _, m := range mons {
		if m.abortedOnLookup() {
			n++
		}
	}
	return n
}

// readMonitors reads the state and the log of the three monitors. ceph-mon is the first
// process of its container, so the container stops with it. A monitor may only have ended by
// the failed lookup.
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
		if !m.abortedOnLookup() && m != (monitor{Running: true}) {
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
