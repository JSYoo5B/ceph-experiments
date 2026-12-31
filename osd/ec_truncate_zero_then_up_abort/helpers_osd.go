package ec_truncate_zero_then_up_abort

import (
	"errors"
	"io"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// osd is what an OSD showed after the operation.
type osd struct {
	ID      int
	Running bool
	// Assertion is the assertion that ended the OSD, if its log shows one.
	Assertion string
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
		o := osd{ID: c.ID, Running: state.Running, Assertion: failedAssertion(string(log))}
		lab.T.Logf("%+v, exit code %d", o, state.ExitCode)
		osds = append(osds, o)
	}
	return osds
}

// failedAssertion returns the failed assertion in log if the signal handler of
// the daemon reports the abort after it.
func failedAssertion(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	line, _, _ := strings.Cut(after, "\n")
	return "ceph_assert(" + line
}

func (o osd) runs() bool { return o.Running && o.Assertion == "" }

func (o osd) abortedOnSizes() bool {
	return !o.Running && strings.HasPrefix(o.Assertion, "ceph_assert(op.truncate->first == op.truncate->second)")
}

func allRun(osds []osd) bool {
	for _, o := range osds {
		if !o.runs() {
			return false
		}
	}
	return true
}

// abortedOnSizes tells whether at least one OSD aborted because the sizes of the truncates
// differ, and none ended for another reason.
func abortedOnSizes(osds []osd) bool {
	aborted := 0
	for _, o := range osds {
		if o.abortedOnSizes() {
			aborted++
		} else if !o.runs() {
			return false
		}
	}
	return aborted > 0
}
