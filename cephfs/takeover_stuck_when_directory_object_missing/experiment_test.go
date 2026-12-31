package takeover_stuck_when_directory_object_missing

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type startCase struct {
	// removed tells whether the object of the directory is missing at the start of the rank.
	removed bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestStart starts the only rank of a filesystem again.
func TestStart(t *testing.T) {
	for name, c := range map[string]startCase{
		"all objects":              {removed: false, reproducesOnAffected: false},
		"directory object missing": {removed: true, reproducesOnAffected: true},
	} {
		t.Run(name, func(t *testing.T) { testStart(t, c) })
	}
}

func testStart(t *testing.T, c startCase) {
	// Given a filesystem with a directory of which files were open when the MDS ended.
	lab := harness.Start(t)
	const files = 50
	directory := openFiles(lab, "/directory", files)
	flushJournal(lab, directory, files)
	failFilesystem(lab)
	if c.removed {
		lab.Exec("rados", "--pool", lab.FS.MetadataPool, "rm", directory.object())
	}

	// When an MDS starts the rank again. It opens the files that were open before.
	startFilesystem(lab)
	got := waitRank(lab, directory)

	// Then the rank becomes active and lists the directory without an object as damaged. The
	// defect is reproduced if it stays in the state in which it opens the files.
	switch got {
	case rank{State: "up:active", Damaged: c.removed}:
		if c.reproducesOnAffected {
			lab.NotReproduced()
		}
	case rank{State: "up:rejoin"}:
		if !c.reproducesOnAffected {
			t.Fatalf("control not established: %+v", got)
		}
		lab.Reproduced("the rank does not become active while the object of a directory with open files is missing")
	default:
		t.Fatalf("the rank neither becomes active nor stays in up:rejoin: %+v", got)
	}
}
