package fs_authorize_multi_cap_abort_test

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// TestAuthorizeTwoPaths reports whether "ceph fs authorize" with two paths aborts
// the monitors if the client exists.
func TestAuthorizeTwoPaths(t *testing.T) {
	// Given two filesystems and two clients of the first one. A new client can get
	// two paths at once, and an existing one can get a single path.
	lab := harness.Start(t)
	for _, client := range []string{"client.tc-one", "client.tc-two"} {
		require(t, run(t, lab, "ceph", "fs", "authorize", "tc-a", client, "/", "rw"))
	}
	require(t, run(t, lab, "ceph", "fs", "authorize", "tc-b", "client.tc-new", "/", "rw", "/dir", "rw"))
	require(t, run(t, lab, "ceph", "fs", "authorize", "tc-b", "client.tc-one", "/", "rw"))
	if caps := readCaps(t, lab, "client.tc-one"); caps != "allow rw fsname=tc-a, allow rw fsname=tc-b" {
		t.Fatalf("control not established: the client with one more path has %q", caps)
	}

	// When an existing client gets two paths at once.
	r := run(t, lab, "ceph", "fs", "authorize", "tc-b", "client.tc-two", "/", "rw", "/dir", "rw")

	// Then the leader of an affected version aborts, because it expects one, and a
	// fixed one gives the client both.
	mons, caps := readMonitors(t, lab), ""
	if r == succeeded {
		caps = readCaps(t, lab, "client.tc-two")
	}
	lab.Report(judge(r, caps, mons))
}

func require(t *testing.T, r reply) {
	t.Helper()
	if r != succeeded {
		t.Fatalf("control not established: %+v", r)
	}
}

// readCaps returns the MDS capabilities of client. The answer also has its key,
// so it is not printed.
func readCaps(t *testing.T, lab *harness.Lab, client string) string {
	t.Helper()
	entities := harness.Decode[[]struct {
		Caps struct {
			MDS string `json:"mds"`
		} `json:"caps"`
	}](t, lab.Exec("ceph", "auth", "get", client, "--format", "json"))
	if len(entities) != 1 {
		t.Fatalf("%s has %d entries", client, len(entities))
	}
	t.Logf("%s: mds %q", client, entities[0].Caps.MDS)
	return entities[0].Caps.MDS
}

// run runs a command that may lose its monitor. A client sends it again to the
// next one and gets no answer once the quorum is lost.
func run(t *testing.T, lab *harness.Lab, args ...string) reply {
	t.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: args[1],
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		t.Fatalf("%q: %v", args, err)
	}
	r := reply{Answered: !result.TimedOut, ExitCode: result.ExitCode}
	t.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

// readMonitors reads the state and the log of every monitor. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(t *testing.T, lab *harness.Lab) []monitor {
	t.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	var mons []monitor
	for _, m := range containers {
		state, err := m.State(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		logs, err := m.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		mon := monitor{Running: state.Running, Crash: crashReport(string(log))}
		t.Logf("mon.%s: %+v", m.DaemonName, mon)
		mons = append(mons, mon)
	}
	return mons
}
