package fs_authorize_multi_cap_abort

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAuthorizeTwoPaths gives an existing client access to two paths with one command.
func TestAuthorizeTwoPaths(t *testing.T) {
	// Given two filesystems and two clients of the first one. A new client can get two paths
	// at once, and an existing one can get a single path.
	lab := harness.Start(t)
	requireSucceeded(t, authorize(lab, "tc-a", "client.tc-one", "/", "rw"))
	requireSucceeded(t, authorize(lab, "tc-a", "client.tc-two", "/", "rw"))
	requireSucceeded(t, authorize(lab, "tc-b", "client.tc-new", "/", "rw", "/dir", "rw"))
	requireSucceeded(t, authorize(lab, "tc-b", "client.tc-one", "/", "rw"))
	requireCaps(t, readCaps(lab, "client.tc-one"), "allow rw fsname=tc-a, allow rw fsname=tc-b")

	// When an existing client gets two paths at once.
	got := authorize(lab, "tc-b", "client.tc-two", "/", "rw", "/dir", "rw")

	// Then it has both. The defect is reproduced if the leader of the monitors aborts,
	// because it expects one path. The command then gets no answer, because the client also
	// sends it to the next leader.
	mons := readMonitors(lab)
	requireNoOtherEnd(t, mons)
	switch aborted := countAborted(mons); {
	case aborted > 0 && !got.Answered:
		lab.Reproduced("monitors aborted on the second path and the command got no answer")
	case aborted == 0 && got == succeeded:
		// The monitor drops the slash of /dir when it merges the capabilities.
		requireCaps(t, readCaps(lab, "client.tc-two"), "allow rw fsname=tc-a, allow rw fsname=tc-b, allow rw fsname=tc-b path=dir")
		lab.NotReproduced()
	default:
		t.Fatalf("%d monitors aborted, but the command has the result %+v", aborted, got)
	}
}
