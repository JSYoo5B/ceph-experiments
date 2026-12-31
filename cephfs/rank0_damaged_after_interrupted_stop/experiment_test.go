package rank0_damaged_after_interrupted_stop

import (
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestInterruptedStop kills the active MDS at the end of a stop of the filesystem.
func TestInterruptedStop(t *testing.T) {
	// Given a filesystem with files, an active MDS and a standby. It can go down and up
	// again and keeps the files.
	lab := harness.Start(t)
	filesystem := lab.FS.FilesystemName
	addStandby(lab)
	writeFiles(lab)
	lab.Exec("ceph", "fs", "set", filesystem, "down", "true")
	requireStopped(t, waitStop(lab))
	lab.Exec("ceph", "fs", "set", filesystem, "down", "false")
	waitActive(lab)
	requireFiles(lab)

	// When it goes down once more, and the active MDS dies right after the last event in its
	// journal, which is the point 10 of mds_kill_shutdown_at. The standby takes over.
	active, standby := findDaemons(lab)
	lab.Exec("ceph", "config", "set", "mds."+active.DaemonName, "mds_kill_shutdown_at", "10")
	waitOption(lab, active, "mds_kill_shutdown_at", "10")
	lab.Exec("ceph", "fs", "set", filesystem, "down", "true")
	waitKilled(lab, active)
	got := waitStop(lab)

	// Then the standby ends the stop, and the files are still there. The defect is
	// reproduced if it takes the journal without a subtree for damage of rank 0.
	log := readLog(lab, standby)
	switch {
	case slices.Equal(got.Damaged, []int{0}) && strings.Contains(log, "No subtrees found for root MDS rank!"):
		lab.Reproduced("rank 0 is damaged after its MDS died at the end of a stop")
	case got.stopped():
		lab.Exec("ceph", "fs", "set", filesystem, "down", "false")
		waitActive(lab)
		requireFiles(lab)
		lab.NotReproduced()
	default:
		t.Fatalf("the interrupted stop neither ended nor left the damage of a journal without a subtree: %+v", got)
	}
}
