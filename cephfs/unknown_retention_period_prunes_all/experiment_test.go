package unknown_retention_period_prunes_all

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestUnknownPeriod gives the snapshots of a directory a retention with a period that does
// not exist.
func TestUnknownPeriod(t *testing.T) {
	// Given two directories, each with five old scheduled snapshots, one with the name
	// "manual", and a schedule for every minute.
	lab := harness.Start(t)
	enableSchedules(lab)
	createSnapshots(lab, "/known", old)
	createSnapshots(lab, "/unknown", old)
	known := addSchedule(lab, "/known", "1m")
	unknown := addSchedule(lab, "/unknown", "1m")

	// When one gets the retention 10n, which keeps the ten newest snapshots, and the other
	// one 2T, whose period does not exist. As soon as a schedule has taken three more
	// snapshots, one pass with the retention has ended.
	requireAccepted(t, addRetention(lab, "/known", "n", "10"))
	answer := addRetention(lab, "/unknown", "T", "2")
	knownBefore, unknownBefore := countCreated(lab, known), countCreated(lab, unknown)
	waitCreated(lab, known, knownBefore+3)
	requireAllLeft(t, listSnapshots(lab, "/known"))
	waitCreated(lab, unknown, unknownBefore+3)
	got := listSnapshots(lab, "/unknown")

	// Then the manager has refused the unknown period, and all snapshots are left. The
	// defect is reproduced if it has accepted the period and has deleted all scheduled
	// snapshots.
	switch {
	case answer == accepted && got == onlyManualLeft:
		lab.Reproduced("a retention with an unknown period deletes all scheduled snapshots")
	case answer == refused && got == allLeft:
		lab.NotReproduced()
	default:
		t.Fatalf("the retention 2T is %s, but the directory has the snapshots %+v", answer, got)
	}
}
