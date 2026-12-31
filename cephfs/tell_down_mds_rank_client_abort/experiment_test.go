package tell_down_mds_rank_client_abort

import (
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestTellDownRank sends a command to an MDS rank that no MDS holds.
func TestTellDownRank(t *testing.T) {
	// Given a filesystem with one MDS, whose rank 0 answers the command.
	lab := harness.Start(t)
	rank := "mds." + lab.FS.FilesystemName + ":0"
	requireSessions(t, runCeph(lab, "tell", rank, "session", "ls"))

	// When the filesystem is failed, so that no MDS holds rank 0, and the same command is
	// sent.
	lab.Exec("ceph", "fs", "fail", lab.FS.FilesystemName)
	requireFailedRank(lab, 0)
	got := runCeph(lab, "tell", rank, "session", "ls")

	// Then the command reports that the rank is down. The defect is reproduced if it aborts,
	// because nothing catches the exception for a rank without an MDS.
	switch {
	case got.Exit == aborted && strings.Contains(got.Output, "std::out_of_range"):
		lab.Reproduced("the ceph command aborted")
	case got.Exit == eagain && strings.Contains(got.Output, "Error EAGAIN"):
		lab.NotReproduced()
	default:
		t.Fatalf("the command neither aborted on the rank nor reported that it is down: %+v", got)
	}
}
