package multidelete_notification_use_after_free

import (
	"errors"
	"io"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// gateway is what the gateway shows after a request.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has one.
	Crash string
}

// readGateway reads the state and the log of the gateway. radosgw is the first process of
// its container, so the container stops with it.
func readGateway(lab *harness.Lab) gateway {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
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

// crashReport returns the report of the signal handler of the daemon with its backtrace. It
// is empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}
