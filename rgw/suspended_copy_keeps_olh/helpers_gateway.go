package suspended_copy_keeps_olh

import (
	"errors"
	"io"
	"regexp"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// gateway is what the gateway showed after the last request. Crash is the end of its log
// if it aborted while it served a request.
type gateway struct {
	Running bool
	Crash   string
}

// decodeError is the exception that nobody catches in 17.2.7. The libraries of a release
// can have another version in the name.
var decodeError = regexp.MustCompile(`terminate called after throwing an instance of 'ceph::buffer::\w+::end_of_buffer'`)

// readGateway reads the state and the log of the gateway. radosgw is the first process
// of its container, so the container stops with it. If the last request got no answer, the
// gateway has a minute to write its report and end.
func readGateway(lab *harness.Lab, last reply) gateway {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && last.Lost && state.Running && time.Now().Before(deadline); {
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
	g := gateway{Running: state.Running, Crash: crashInRequest(string(log))}
	lab.T.Logf("gateway running %t, exit code %d, crash in a request:\n%s", g.Running, state.ExitCode, g.Crash)
	return g
}

// crashInRequest returns the log after the last finished request up to the report of the
// signal that ended the gateway. It is empty if there is no such report, or if no request
// had started by then.
func crashInRequest(log string) string {
	log, _, crashed := strings.Cut(log, "*** Caught signal (Aborted) **")
	log = log[strings.LastIndex(log, "====== req done")+1:]
	if !crashed || !strings.Contains(log, "====== starting new request") {
		return ""
	}
	return log
}
