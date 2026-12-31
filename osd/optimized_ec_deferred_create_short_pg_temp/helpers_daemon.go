package optimized_ec_deferred_create_short_pg_temp

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

// daemon is what a monitor or OSD showed. If it stopped with a failed assertion, Crash
// has it, and InMapping tells whether the abort was in the function that maps a
// temporary acting set.
type daemon struct {
	Running, InMapping bool
	Crash              string
}

func allRun(daemons map[string]daemon) bool {
	for _, d := range daemons {
		if !d.Running {
			return false
		}
	}
	return true
}

// abortedInMapping tells whether at least one daemon aborted while it mapped a temporary
// acting set, and none ended for another reason.
func abortedInMapping(daemons map[string]daemon) bool {
	aborted := 0
	for _, d := range daemons {
		if d.InMapping {
			aborted++
		} else if !d.Running {
			return false
		}
	}
	return aborted > 0
}

// readDaemons reads the state and the log of the monitors and OSDs. The daemon is
// the first process of its container, so the container stops with it.
func readDaemons(lab *harness.Lab) map[string]daemon {
	lab.T.Helper()
	mons, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	daemons := map[string]daemon{}
	for _, m := range mons {
		daemons["mon."+m.DaemonName] = readDaemon(lab, m)
	}
	for _, osd := range osds {
		daemons[fmt.Sprintf("osd.%d", osd.ID)] = readDaemon(lab, osd)
	}
	return daemons
}

func readDaemon(lab *harness.Lab, c testcontainers.Container) daemon {
	lab.T.Helper()
	state, err := c.State(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	if state.Running {
		return daemon{Running: true}
	}
	return crashReport(readLog(lab, c))
}

// The log of a daemon that aborts, and the function in its backtrace that reads as many
// OSDs from a temporary acting set as the pool is wide.
const (
	aborted = "*** Caught signal (Aborted) **"
	mapping = "OSDMap::pgtemp_undo_primaryfirst("
)

var assertion = regexp.MustCompile("(?:FAILED ceph_assert\\(|Assertion [`'])([^\n]*)")

// crashReport reads the log of a daemon that ended.
func crashReport(log string) daemon {
	m := assertion.FindStringSubmatch(log)
	_, backtrace, found := strings.Cut(log, aborted)
	if m == nil || !found {
		return daemon{}
	}
	return daemon{Crash: m[1], InMapping: strings.Contains(backtrace, mapping)}
}

func readOSDLog(lab *harness.Lab, id int) string {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	for _, osd := range osds {
		if osd.ID == id {
			return readLog(lab, osd)
		}
	}
	lab.T.Fatalf("no container has osd.%d", id)
	return ""
}

func readLog(lab *harness.Lab, c testcontainers.Container) string {
	lab.T.Helper()
	logs, err := c.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	return strings.ToValidUTF8(string(log), "")
}
