package tell_down_mds_rank_client_abort

import (
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// aborted is the exit code of a command that SIGABRT ended.
	aborted = 128 + 6
	// eagain is the exit code of ceph for EAGAIN, the error for a rank that is down.
	eagain = 11
)

// command is the exit code and the output of a ceph command.
type command struct {
	Exit   int
	Output string
}

// runCeph runs a ceph command for at most a minute, because it could wait for the rank.
func runCeph(lab *harness.Lab, args ...string) command {
	lab.T.Helper()
	exit, out, err := harness.ExecCombined(lab.Ctx, lab.Client, append([]string{"timeout", "60", "ceph"}, args...)...)
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("ceph %s: exit code %d:\n%s", strings.Join(args, " "), exit, out)
	return command{exit, string(out)}
}

// requireSessions requires the JSON list of the sessions, which can follow messages of the
// client.
func requireSessions(t *testing.T, c command) {
	t.Helper()
	if c.Exit != 0 || !strings.HasSuffix(strings.TrimSpace(c.Output), "]") {
		t.Fatalf("control not established: the sessions of the active rank: %+v", c)
	}
}

// requireFailedRank requires that the filesystem reports this rank as failed and no other.
func requireFailedRank(lab *harness.Lab, rank int) {
	lab.T.Helper()
	failed := harness.Decode[struct {
		Map struct {
			Failed []int `json:"failed"`
		} `json:"mdsmap"`
	}](lab.T, lab.Exec("ceph", "fs", "get", lab.FS.FilesystemName, "--format", "json")).Map.Failed
	if !slices.Equal(failed, []int{rank}) {
		lab.T.Fatalf("condition not established: the failed ranks are %v, want only %d", failed, rank)
	}
}
