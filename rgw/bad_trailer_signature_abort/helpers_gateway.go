package bad_trailer_signature_abort

import (
	"errors"
	"io"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// gateway is what the gateway showed after the upload.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has
	// one.
	Crash string
	// Cause is the exception that nobody caught before this signal.
	Cause string
}

// signatureError is the exception of the check of the trailer. rgw::io::Exception
// is another name of std::system_error, and ERR_SIGNATURE_NO_MATCH is 2027.
const signatureError = "std::system_error: Unknown error 2027"

func (g gateway) aborted() bool {
	return strings.HasPrefix(g.Crash, "*** Caught signal (Aborted) **")
}

// readGateway reads the state and the log of the gateway. radosgw is the first
// process of its container, so the container stops with it. If the upload got no
// answer, the gateway has a minute to write its report and end.
func readGateway(lab *harness.Lab, upload reply) gateway {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	for deadline := time.Now().Add(time.Minute); err == nil && upload.Lost && state.Running && time.Now().Before(deadline); {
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
	g := gateway{Running: state.Running, Crash: crashReport(string(log)), Cause: abortCause(string(log))}
	lab.T.Logf("gateway running %t, exit code %d, exception %q, crash report:\n%s", g.Running, state.ExitCode, g.Cause, g.Crash)
	return g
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

// abortCause returns the type and the message of the exception that ended the
// daemon. It is empty without one before the report of the signal.
func abortCause(log string) string {
	log, _, crashed := strings.Cut(log, "*** Caught signal ")
	_, after, thrown := strings.Cut(log, "terminate called after throwing an instance of '")
	if !crashed || !thrown {
		return ""
	}
	name, after, _ := strings.Cut(after, "'")
	_, message, _ := strings.Cut(after, "what():")
	message, _, _ = strings.Cut(message, "\n")
	return name + ": " + strings.TrimSpace(message)
}
