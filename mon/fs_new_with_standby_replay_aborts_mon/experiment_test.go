package fs_new_with_standby_replay_aborts_mon

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCreate creates a filesystem with an option in the same command.
func TestCreate(t *testing.T) {
	// Given three monitors and empty pools. As the controls, a filesystem can be created with
	// another option, and an existing one can allow standby-replay.
	lab := harness.Start(t)
	createPools(lab, "tc-control")
	createPools(lab, "tc-replay")
	requireSucceeded(t, createFilesystem(lab, "tc-control", "max_mds", "2"))
	requireFilesystem(lab, "tc-control", filesystem{MaxMDS: 2})
	lab.Exec("ceph", "fs", "set", "tc-control", "allow_standby_replay", "true")
	requireFilesystem(lab, "tc-control", filesystem{MaxMDS: 2, StandbyReplay: true})

	// When a new filesystem is to allow standby-replay from the start.
	got := createFilesystem(lab, "tc-replay", "allow_standby_replay", "true")

	// Then it does. The defect is reproduced if the leader of the monitors aborts, because it
	// looks for the filesystem before it is in the map. The command then gets no answer,
	// because the client also sends it to the next leader.
	switch aborted := countAborted(readMonitors(lab)); {
	case aborted > 0 && !got.Answered:
		lab.Reproduced("monitors aborted and the command got no answer")
	case aborted == 0 && got == succeeded:
		requireFilesystem(lab, "tc-replay", filesystem{MaxMDS: 1, StandbyReplay: true})
		lab.NotReproduced()
	default:
		t.Fatalf("%d monitors aborted, but the command has the result %+v", aborted, got)
	}
}
