package s3select_json_where_crash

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
	// Crash is the report of the signal that ended the gateway, if its log has one.
	Crash string
}

// fromClause is the function that reads the first part of the FROM clause.
const fromClause = "s3selectEngine::json_object::init_json_processor("

// crashedInFromClause reports whether a signal ended the gateway in this function. Reading
// the first element of an empty list is undefined, so the signal can be a segmentation fault
// or an abort.
func (g gateway) crashedInFromClause() bool {
	return !g.Running && strings.Contains(g.Crash, fromClause) &&
		(strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **") ||
			strings.HasPrefix(g.Crash, "*** Caught signal (Aborted) **"))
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
