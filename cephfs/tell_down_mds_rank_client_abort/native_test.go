package tell_down_mds_rank_client_abort_test

import (
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestTellDownRank reports whether a command to an MDS rank that is down aborts
// the client that sends it.
func TestTellDownRank(t *testing.T) {
	// Given a filesystem whose rank 0 answers a command.
	lab := harness.Start(t)
	fs := lab.FS.FilesystemName
	if c := listSessions(t, lab, fs); c.Exit != 0 || !strings.HasSuffix(strings.TrimSpace(c.Output), "]") {
		t.Fatalf("control not established: the sessions of the active rank: %+v", c)
	}

	// When the filesystem is failed, so that no MDS holds rank 0, and the same
	// command is sent.
	lab.Exec("ceph", "fs", "fail", fs)
	if ranks := failedRanks(t, lab.Exec("ceph", "fs", "get", fs, "--format", "json")); len(ranks) != 1 || ranks[0] != 0 {
		t.Fatalf("condition not established: the failed ranks are %v", ranks)
	}
	c := listSessions(t, lab, fs)

	// Then an affected client aborts, and a fixed one reports that the rank is down.
	lab.Report(judge(c))
}

// listSessions asks rank 0 of the filesystem for its sessions, a JSON list that
// can follow messages of the client. timeout ends a command that waits for the
// rank.
func listSessions(t *testing.T, lab *harness.Lab, fs string) command {
	t.Helper()
	exit, out, err := harness.ExecCombined(lab.Ctx, lab.Client, "timeout", "60", "ceph", "tell", "mds."+fs+":0", "session", "ls")
	if err != nil {
		t.Fatal(err)
	}
	c := command{exit, string(out)}
	t.Logf("exit code %d:\n%s", c.Exit, c.Output)
	return c
}
