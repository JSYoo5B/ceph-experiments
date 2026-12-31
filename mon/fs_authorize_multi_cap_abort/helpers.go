package fs_authorize_multi_cap_abort

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// onePathOnly is the assertion of an affected monitor that a client gets one path.
const onePathOnly = "newcap.grants.size() == 1"

// reply is the answer to a command, if there was one.
type reply struct {
	Answered bool
	ExitCode int
}

var succeeded = reply{Answered: true}

// monitor is what a monitor showed. Crash is the report in its log, if it has
// one.
type monitor struct {
	Running bool
	Crash   string
}

func (m monitor) abortedOnSecondPath() bool {
	return !m.Running && strings.Contains(m.Crash, onePathOnly)
}

func countAborted(mons []monitor) int {
	n := 0
	for _, m := range mons {
		if m.abortedOnSecondPath() {
			n++
		}
	}
	return n
}

// crashReport returns the failed assertion that ended a monitor. It is empty if
// log does not end in an abort.
func crashReport(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	return strings.TrimSuffix(strings.TrimSpace(condition), ")")
}

// authorize runs "ceph fs authorize" with pairs of a path and an access. A client that loses
// its monitor sends the command again to the next one and gets no answer once the quorum is
// lost, so the command has 45 seconds.
func authorize(lab *harness.Lab, filesystem, client string, access ...string) reply {
	lab.T.Helper()
	args := append([]string{"ceph", "fs", "authorize", filesystem, client}, access...)
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: "fs authorize",
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		lab.T.Fatalf("%q: %v", args, err)
	}
	r := reply{Answered: !result.TimedOut, ExitCode: result.ExitCode}
	lab.T.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

// readCaps returns the MDS capabilities of client. The answer also has its key,
// so it is not printed.
func readCaps(lab *harness.Lab, client string) string {
	lab.T.Helper()
	entities := harness.Decode[[]struct {
		Caps struct {
			MDS string `json:"mds"`
		} `json:"caps"`
	}](lab.T, lab.Exec("ceph", "auth", "get", client, "--format", "json"))
	if len(entities) != 1 {
		lab.T.Fatalf("%s has %d entries", client, len(entities))
	}
	lab.T.Logf("%s: mds %q", client, entities[0].Caps.MDS)
	return entities[0].Caps.MDS
}

// readMonitors reads the state and the log of the three monitors. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(lab *harness.Lab) []monitor {
	lab.T.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil || len(containers) != 3 {
		lab.T.Fatalf("got %d monitors, want 3: %v", len(containers), err)
	}
	var mons []monitor
	for _, m := range containers {
		state, err := m.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		logs, err := m.Logs(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			lab.T.Fatal(err)
		}
		mon := monitor{Running: state.Running, Crash: crashReport(string(log))}
		lab.T.Logf("mon.%s: %+v", m.DaemonName, mon)
		mons = append(mons, mon)
	}
	return mons
}

func requireSucceeded(t *testing.T, r reply) {
	t.Helper()
	if r != succeeded {
		t.Fatalf("control not established: the command has the result %+v", r)
	}
}

func requireCaps(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Fatalf("the client has the capabilities %q, want %q", got, want)
	}
}

// requireNoOtherEnd requires that each monitor runs or has aborted on the second path.
func requireNoOtherEnd(t *testing.T, mons []monitor) {
	t.Helper()
	for _, m := range mons {
		if !m.abortedOnSecondPath() && (!m.Running || m.Crash != "") {
			t.Fatalf("a monitor ended for another reason: %+v", m)
		}
	}
}
