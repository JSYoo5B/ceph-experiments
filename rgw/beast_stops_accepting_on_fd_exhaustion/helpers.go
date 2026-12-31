package beast_stops_accepting_on_fd_exhaustion

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// port is the HTTP port of the gateway in its container.
const port = "7480"

// The programs run in the container of the gateway.
var (
	// getProgram also looks from the inside whether the gateway has accepted the
	// connection, which has to be open meanwhile.
	//
	//go:embed get_and_check_accept.py
	getProgram string
	// limitProgram changes the limit of the process that runs.
	//
	//go:embed limit_descriptors.py
	limitProgram string
	// openProgram holds all connections in one process.
	//
	//go:embed open_idle_connections.py
	openProgram string
)

// answer is the result of a GET: the status, or the error without an answer.
type answer struct {
	Status int
	Error  string
	// Accepted tells whether the gateway had accepted the connection when the 30 seconds
	// for the answer were over. It is nil after another error, or if the connection was
	// gone.
	Accepted *bool
}

// notAccepted tells whether the GET waited the whole time on a connection that the gateway
// did not accept.
func (a answer) notAccepted() bool {
	return a.Error == "timeout" && a.Accepted != nil && !*a.Accepted
}

func (a answer) String() string {
	accepted := "unknown"
	if a.Accepted != nil {
		accepted = fmt.Sprint(*a.Accepted)
	}
	return fmt.Sprintf("status %d, error %q, accepted %s", a.Status, a.Error, accepted)
}

// get sends a GET to the gateway and waits 30 seconds for the answer.
func get(lab *harness.Lab) answer {
	lab.T.Helper()
	a := harness.Decode[answer](lab.T, lab.ExecIn(lab.Gateway, "python3", "-c", getProgram, port, "30"))
	lab.T.Logf("GET: %s", a)
	return a
}

// limitDescriptors lowers the limit of the gateway to spare more file descriptors than it
// has open, and returns the limit.
func limitDescriptors(lab *harness.Lab, spare int) int {
	lab.T.Helper()
	limit := harness.Decode[int](lab.T, lab.ExecIn(lab.Gateway, "python3", "-c", limitProgram, fmt.Sprint(spare)))
	lab.T.Logf("the gateway may have %d descriptors", limit)
	return limit
}

// descriptors are the numbers of file descriptors that the gateway had open while the idle
// connections were there and five seconds after they were closed.
type descriptors struct{ During, After int }

func openIdleConnections(lab *harness.Lab, count int) descriptors {
	lab.T.Helper()
	d := harness.Decode[descriptors](lab.T, lab.ExecIn(lab.Gateway, "python3", "-c", openProgram, port, fmt.Sprint(count)))
	lab.T.Logf("open descriptors: %+v", d)
	return d
}

func requireAnswer(t *testing.T, a answer) {
	t.Helper()
	if a.Status != http.StatusOK {
		t.Fatalf("control not established: the GET before the flood: %s", a)
	}
}

// requireLimitReached requires that the gateway refused a connection because it had no
// descriptor for it, and that it has free ones again.
func requireLimitReached(lab *harness.Lab, d descriptors, limit int) {
	lab.T.Helper()
	logs, err := lab.Gateway.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	refusals := strings.Count(string(log), "accept failed: Too many open files")
	if refusals == 0 || d.During < limit || d.After >= limit {
		lab.T.Fatalf("condition not established: the flood did not use up the %d descriptors for a while: %+v, %d refusals in the log", limit, d, refusals)
	}
}

func requireRunning(lab *harness.Lab) {
	lab.T.Helper()
	state, err := lab.Gateway.State(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	if !state.Running {
		lab.T.Fatal("the gateway ended")
	}
}
