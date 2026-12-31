package fsync_hangs_under_write_delegation

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type fsyncCase struct {
	file string
	// delegation makes the client hold a write delegation for the file.
	delegation bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestFsync writes a file and calls fsync with or without a write delegation for the file.
func TestFsync(t *testing.T) {
	// The cases share the cluster: each has a client and a file of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]fsyncCase{
		"without a delegation": {
			file: "plain", delegation: false,
			reproducesOnAffected: false,
		},
		"under a write delegation": {
			file: "delegated", delegation: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testFsync(lab.In(t), c) })
	}
}

func testFsync(lab *harness.Lab, c fsyncCase) {
	// Given the filesystem that the cases share. It needs no preparation.

	// When a client without the object cacher (client_oc=false) writes to a new file and
	// calls fsync. One Python program does all of this, because the delegation ends with
	// the process of the client:
	//  1. It creates the file.
	//  2. With delegation, it takes a write delegation for the file.
	//  3. It writes 4 KiB.
	//  4. It calls fsync and waits for 30 seconds.
	got := writeAndFsync(lab, c.file, c.delegation)

	// Then fsync succeeds. The defect is reproduced if it does not return, because the
	// client waits for the end of its own delegation.
	if !c.reproducesOnAffected {
		requireSuccess(lab.T, got)
		return
	}
	switch {
	case !got.Answered:
		lab.Reproduced("fsync does not return under a write delegation")
	case got == succeeded:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("fsync failed under the delegation: %+v", got)
	}
}
