package fast_ec_truncate_stripe_aligned

import (
	"errors"
	"io"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// osd is what an OSD showed after the truncate.
type osd struct {
	ID      int
	Running bool
	// Crash is the report of the signal that ended the OSD, if its log has one.
	Crash string
}

// readOSDs reads the state and the log of all three OSDs. ceph-osd is the first
// process of its container, so the container stops with it.
func readOSDs(lab *harness.Lab) []osd {
	lab.T.Helper()
	containers, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	if len(containers) != 3 {
		lab.T.Fatalf("got %d OSDs, want 3", len(containers))
	}
	var osds []osd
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
		o := osd{ID: c.ID, Running: state.Running, Crash: crashReport(string(log))}
		lab.T.Logf("osd.%d running %t, exit code %d, crash report:\n%s", o.ID, o.Running, state.ExitCode, o.Crash)
		osds = append(osds, o)
	}
	return osds
}

// crashReport returns the report of the signal handler of the daemon with its
// backtrace. It is empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}

func (o osd) runs() bool { return o.Running && o.Crash == "" }

// abortedInWritePlan tells whether the OSD aborted while it planned the write of an
// optimized pool.
func (o osd) abortedInWritePlan() bool {
	return !o.Running && strings.HasPrefix(o.Crash, "*** Caught signal (Aborted) **") &&
		strings.Contains(o.Crash, "ECTransaction::WritePlanObj::WritePlanObj")
}

func allRun(osds []osd) bool {
	for _, o := range osds {
		if !o.runs() {
			return false
		}
	}
	return true
}

// abortedInWritePlan tells whether at least one OSD aborted while it planned the write, and
// none ended for another reason.
func abortedInWritePlan(osds []osd) bool {
	aborted := 0
	for _, o := range osds {
		if o.abortedInWritePlan() {
			aborted++
		} else if !o.runs() {
			return false
		}
	}
	return aborted > 0
}
