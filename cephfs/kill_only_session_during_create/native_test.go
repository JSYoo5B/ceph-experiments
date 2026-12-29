package kill_only_session_during_create_test

import (
	_ "embed"
	"errors"
	"io"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed kill.py
var killProgram string

// TestKillOnlySession reports whether the MDS aborts if its only session is killed
// while a create of the client waits for the journal.
func TestKillOnlySession(t *testing.T) {
	// Given an MDS that goes on when the session of an idle client is killed, and
	// when there is another session during a create.
	lab := harness.Start(t)
	for _, c := range []struct {
		options []string
		want    kill
	}{
		{nil, kill{Sessions: 1, Blocklisted: true}},
		{[]string{"create", "other"}, kill{Sessions: 2, Waited: true, Blocklisted: true}},
	} {
		if k, m := killSession(t, lab, c.options...), readMDS(t, lab); k != c.want || m != (daemon{Running: true}) {
			t.Fatalf("control not established: %q: %+v, %+v", c.options, k, m)
		}
	}

	// When the only session is killed during a create.
	if k := killSession(t, lab, "create"); k != (kill{Sessions: 1, Waited: true, Blocklisted: true}) {
		t.Fatalf("condition not established: %+v", k)
	}

	// Then an affected MDS aborts, because it counts no session when it answers the
	// create, and a fixed one runs.
	lab.Report(judge(readMDS(t, lab)))
}

func killSession(t *testing.T, lab *harness.Lab, options ...string) kill {
	t.Helper()
	k := harness.Decode[kill](t, lab.Python(killProgram, append([]string{lab.FS.FilesystemName}, options...)...))
	t.Logf("kill with %q: %+v", options, k)
	return k
}

// readMDS reads the state and the log of the MDS. ceph-mds is the first process of
// its container, so the container stops with it.
func readMDS(t *testing.T, lab *harness.Lab) daemon {
	t.Helper()
	// An aborting MDS can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	mdss := lab.FS.MDSs()
	if len(mdss) != 1 {
		t.Fatalf("got %d MDSs, want 1", len(mdss))
	}
	state, err := mdss[0].State(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := mdss[0].Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	d := daemon{Running: state.Running, Crash: crashReport(string(log))}
	t.Logf("MDS: %+v", d)
	return d
}
