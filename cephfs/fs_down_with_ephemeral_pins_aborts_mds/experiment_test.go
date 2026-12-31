package fs_down_with_ephemeral_pins_aborts_mds

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type downCase struct {
	// distribute spreads the directories over the ranks with ephemeral pins.
	distribute bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestDown takes a filesystem with two active MDSs down.
func TestDown(t *testing.T) {
	for name, c := range map[string]downCase{
		"without pins": {
			distribute:           false,
			reproducesOnAffected: false,
		},
		"with directories pinned to both ranks": {
			distribute:           true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testDown(t, c) })
	}
}

func testDown(t *testing.T, c downCase) {
	// Given a filesystem with two active MDSs and a standby, and 16 directories with a file
	// each. The attribute spreads them over both ranks by a hash.
	lab := harness.Start(t)
	if err := lab.FS.ScaleMDS(lab.Ctx, 2, 1); err != nil {
		t.Fatal(err)
	}
	makeFiles(lab, "/tree", 16)
	if c.distribute {
		setAttribute(lab, "/tree", "ceph.dir.pin.distributed", "1")
		waitDistributed(lab, "/tree")
	}
	requireFiles(lab, "/tree", 16)

	// When the filesystem is taken down.
	lab.Exec("ceph", "fs", "set", lab.FS.FilesystemName, "down", "true")
	got := waitForShutdown(lab, 3*time.Minute)

	// Then both ranks stop, and the filesystem can come back with its data. The defect is
	// reproduced if an MDS aborts instead, because no rank is left for a pin.
	if !c.reproducesOnAffected {
		requireDown(t, got)
		requireReturn(lab, "/tree", 16)
		return
	}
	switch {
	case got.abortedOnPin():
		lab.Reproduced("an MDS aborted and the filesystem did not go down")
	case got.down():
		requireReturn(lab, "/tree", 16)
		lab.NotReproduced()
	default:
		t.Fatalf("the filesystem neither went down nor aborted an MDS on a pin: %+v", got)
	}
}
