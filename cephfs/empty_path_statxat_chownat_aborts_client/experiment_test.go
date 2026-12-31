package empty_path_statxat_chownat_aborts_client

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type pathCase struct {
	// path is relative to an open directory. The empty path is the directory itself.
	path string
	// chownFlags are the flags of ceph_chownat. ceph_statxat gets none, because the affected
	// versions refuse AT_EMPTY_PATH there before they look at the path.
	chownFlags int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestCallAtOpenDirectory calls ceph_statxat and ceph_chownat of libcephfs with a directory
// that is open and a path below it.
func TestCallAtOpenDirectory(t *testing.T) {
	for name, c := range map[string]pathCase{
		"the name of a file": {
			path:                 "file",
			reproducesOnAffected: false,
		},
		"an empty path": {
			path: "", chownFlags: atEmptyPath,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCallAtOpenDirectory(t, c) })
	}
}

func testCallAtOpenDirectory(t *testing.T, c pathCase) {
	// Given a directory with a file. Their owner is root.
	lab := harness.Start(t)
	makeDirectoryWithFile(lab, "/dir", "file")

	// When one client calls ceph_statxat and another one ceph_chownat, each in a process of
	// its own that has the directory open.
	stat := callAt(lab, "statxat", "/dir", c.path, 0)
	chown := callAt(lab, "chownat", "/dir", c.path, c.chownFlags)

	// Then both calls return. The defect is reproduced if both abort their process.
	if !c.reproducesOnAffected {
		requireSuccess(t, stat, 0)
		requireSuccess(t, chown, newOwner)
		return
	}
	switch {
	case stat.aborted() && chown.aborted():
		lab.Reproduced("ceph_statxat and ceph_chownat with an empty path abort the client")
	case (stat.failed() || stat.succeeded(0)) && (chown.failed() || chown.succeeded(newOwner)):
		lab.NotReproduced()
	default:
		t.Fatalf("the calls neither both aborted nor both returned a valid result: ceph_statxat %+v, ceph_chownat %+v", stat, chown)
	}
}
