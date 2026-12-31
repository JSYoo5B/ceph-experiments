package limited_client_aborts_mon_when_default_fs_hidden

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestReadRank asks for an MDS by its rank only, which means the default filesystem.
func TestReadRank(t *testing.T) {
	// Given three monitors, two filesystems and a client that may only use tc-b. As the
	// controls, the client gets the MDS while tc-b is the default filesystem, and the
	// administrator gets an answer while tc-a is. This is an error, because tc-a has no MDS.
	lab := harness.Start(t)
	createHidden(lab)
	authorizeLimited(lab)
	lab.Exec("ceph", "fs", "set-default", "tc-b")
	requireMDS(t, readRank(lab, limited))
	lab.Exec("ceph", "fs", "set-default", "tc-a")
	requireError(t, readRank(lab, admin))

	// When the client asks for the MDS while tc-a is the default filesystem.
	got := readRank(lab, limited)

	// Then the command fails, because the client may not see tc-a. The defect is reproduced if
	// the monitor aborts, because it looks for tc-a in the list without it. The command then
	// gets no answer, because the client also sends it to the next monitor.
	switch aborted := countAborted(readMonitors(lab)); {
	case aborted > 0 && !got.Answered:
		lab.Reproduced("monitors aborted and the command got no answer")
	case aborted == 0 && got.failed():
		lab.NotReproduced()
	default:
		t.Fatalf("%d monitors aborted, but the command has the result %+v", aborted, got)
	}
}
