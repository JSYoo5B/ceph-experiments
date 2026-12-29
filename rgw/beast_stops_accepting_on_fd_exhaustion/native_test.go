package beast_stops_accepting_on_fd_exhaustion_test

import (
	_ "embed"
	"errors"
	"io"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// floodProgram uses up the file descriptors of the gateway for a while.
//
//go:embed flood.py
var floodProgram string

// TestAcceptAfterFlood reports whether the gateway never accepts a connection
// again after it once had no file descriptor for one.
func TestAcceptAfterFlood(t *testing.T) {
	// Given a gateway that answers requests.
	lab := harness.Start(t)

	// When more idle connections come than it has file descriptors for, and all
	// are closed again.
	r := harness.Decode[report](t, lab.ExecIn(lab.Gateway, "python3", "-c", floodProgram, "64", "200"))
	t.Logf("%+v", r)

	// Then an affected gateway runs, but does not answer a new connection, and a
	// fixed one answers.
	lab.Report(judge(r, readGateway(t, lab)))
}

func readGateway(t *testing.T, lab *harness.Lab) gateway {
	t.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	g := gateway{Running: state.Running, Refusals: countRefusals(string(log))}
	t.Logf("%+v", g)
	return g
}
