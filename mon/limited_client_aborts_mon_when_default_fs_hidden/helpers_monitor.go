package limited_client_aborts_mon_when_default_fs_hidden

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// monitor is what a monitor showed. Crash has the functions of the crash that ended it.
type monitor struct {
	Running bool
	Crash   string
}

// A crash report has both functions if a lookup in a map without the key ended the search
// for the filesystem of a rank.
const (
	missingKey = "std::__throw_out_of_range"
	lookup     = "FSMap::parse_role"
)

func (m monitor) abortedOnLookup() bool {
	return !m.Running && strings.Contains(m.Crash, missingKey) && strings.Contains(m.Crash, lookup)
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
		m := monitor{Running: state.Running, Crash: crashReport(string(log))}
		lab.T.Logf("mon.%s: %+v", c.DaemonName, m)
		if !m.abortedOnLookup() && m != (monitor{Running: true}) {
			lab.T.Fatalf("mon.%s ended for another reason", c.DaemonName)
		}
		mons = append(mons, m)
	}
	return mons
}

// crashReport returns the signal and the functions of the crash that ended a daemon. It is
// empty without one. The text of the exception is no help, because the daemon writes it in
// parts, and lines of its other threads can come between them.
func crashReport(log string) string {
	_, report, _ := strings.Cut(log, "*** Caught signal ")
	report, _, _ = strings.Cut(report, "NOTE: a copy of the executable")
	return strings.TrimSpace(report)
}
