package upload_part_copy_bad_source_abort

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// gateway is what the gateway shows after a request.
type gateway struct {
	Running bool
	// Crash is the failed assertion and the report of the signal that ended the gateway, if
	// its log has them.
	Crash string
}

// emptyName is the failed assertion about the object name on the affected versions.
const emptyName = "RGWObjectCtx::set_atomic(const rgw_obj&): Assertion `!obj.empty()' failed."

// abortedOnEmptyName reports whether this assertion ended the gateway. It is the first line
// of Crash, and the backtrace follows it.
func (g gateway) abortedOnEmptyName() bool {
	assertion, report, _ := strings.Cut(g.Crash, "\n")
	return !g.Running && strings.HasSuffix(assertion, emptyName) && strings.HasPrefix(report, "*** Caught signal (Aborted) **")
}

func (g gateway) works() bool { return g.Running && g.Crash == "" }

// readGateway reads the state and the log of the gateway. radosgw is the first process of
// its container, so the container stops with it. If a request lost its connection, the
// gateway gets a minute to write its report and end.
func readGateway(lab *harness.Lab, lost bool) gateway {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && lost && state.Running && time.Now().Before(deadline); {
		time.Sleep(time.Second)
		state, err = lab.Gateway.State(lab.Ctx)
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	g := gateway{Running: state.Running, Crash: crashReport(string(log))}
	lab.T.Logf("gateway running %t, exit code %d, crash report:\n%s", g.Running, state.ExitCode, g.Crash)
	return g
}

// crashReport returns the last assertion that failed in log and the report of the signal
// handler of the daemon after it. It is empty without both.
func crashReport(log string) string {
	before, report, found := strings.Cut(log, "*** Caught signal ")
	lines := strings.Split(before, "\n")
	for i := len(lines) - 1; found && i >= 0; i-- {
		if strings.Contains(lines[i], "Assertion") || strings.Contains(lines[i], "FAILED ceph_assert") {
			report, _, _ = strings.Cut(report, " NOTE: ")
			return lines[i] + "\n*** Caught signal " + report
		}
	}
	return ""
}
