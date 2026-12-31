package fs_new_with_standby_replay_aborts_mon

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// reply is the answer to a command, if there was one.
type reply struct {
	Answered bool
	ExitCode int
}

var succeeded = reply{Answered: true}

// createPools creates the two empty pools of a filesystem.
func createPools(lab *harness.Lab, filesystem string) {
	lab.T.Helper()
	for _, pool := range []string{filesystem + "-metadata", filesystem + "-data"} {
		lab.Exec("ceph", "osd", "pool", "create", pool, "8")
	}
}

// createFilesystem runs "ceph fs new" with an option. A client that loses its monitor sends
// the command again to the next one and gets no answer once the quorum is lost, so the command
// has 45 seconds.
func createFilesystem(lab *harness.Lab, name, option, value string) reply {
	lab.T.Helper()
	args := []string{"ceph", "fs", "new", name, name + "-metadata", name + "-data", "set", option, value}
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: "fs new",
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		lab.T.Fatalf("%q: %v", args, err)
	}
	r := reply{Answered: !result.TimedOut, ExitCode: result.ExitCode}
	lab.T.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

// filesystem has the options that the test sets.
type filesystem struct {
	MaxMDS        int
	StandbyReplay bool
}

func readFilesystem(lab *harness.Lab, name string) filesystem {
	lab.T.Helper()
	fs := harness.Decode[struct {
		Map struct {
			MaxMDS int `json:"max_mds"`
			Flags  struct {
				StandbyReplay bool `json:"allow_standby_replay"`
			} `json:"flags_state"`
		} `json:"mdsmap"`
	}](lab.T, lab.Exec("ceph", "fs", "get", name, "--format", "json"))
	return filesystem{fs.Map.MaxMDS, fs.Map.Flags.StandbyReplay}
}

func requireFilesystem(lab *harness.Lab, name string, want filesystem) {
	lab.T.Helper()
	if got := readFilesystem(lab, name); got != want {
		lab.T.Fatalf("the filesystem %s has %+v, want %+v", name, got, want)
	}
}

func requireSucceeded(t *testing.T, r reply) {
	t.Helper()
	if r != succeeded {
		t.Fatalf("control not established: the command has the result %+v", r)
	}
}

// monitor is what a monitor showed. Exception is the uncaught one that ended it.
type monitor struct {
	Running   bool
	Exception string
}

// missingKey is the exception of a lookup in a map without the key.
const missingKey = "std::out_of_range: map::at"

func (m monitor) abortedOnLookup() bool {
	return !m.Running && strings.HasPrefix(m.Exception, missingKey)
}

func countAborted(mons []monitor) int {
	n := 0
	for _, m := range mons {
		if m.abortedOnLookup() {
			n++
		}
	}
	return n
}

// readMonitors reads the state and the log of the three monitors. ceph-mon is the first
// process of its container, so the container stops with it. A monitor may only have ended by
// the failed lookup.
func readMonitors(lab *harness.Lab) []monitor {
	lab.T.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil || len(containers) != 3 {
		lab.T.Fatalf("got %d monitors, want 3: %v", len(containers), err)
	}
	var mons []monitor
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
		m := monitor{Running: state.Running, Exception: uncaughtException(string(log))}
		lab.T.Logf("mon.%s: %+v", c.DaemonName, m)
		if !m.abortedOnLookup() && m != (monitor{Running: true}) {
			lab.T.Fatalf("mon.%s ended for another reason", c.DaemonName)
		}
		mons = append(mons, m)
	}
	return mons
}

// uncaughtException returns the type and the text of the exception that ended a daemon. It is
// empty without one.
func uncaughtException(log string) string {
	_, after, found := strings.Cut(log, "terminate called after throwing an instance of '")
	if !found {
		return ""
	}
	name, after, _ := strings.Cut(after, "'")
	_, text, _ := strings.Cut(after, "what():")
	text, _, _ = strings.Cut(text, "\n")
	return name + ": " + strings.TrimSpace(text)
}
