package ok_to_stop_checks_only_last_osd

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type stopCase struct {
	// positions are the places of the two OSDs in the acting set of three.
	positions [2]int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestOKToStop asks whether two OSDs of a placement group may stop that needs two of its
// three copies, and then stops them.
func TestOKToStop(t *testing.T) {
	for name, c := range map[string]stopCase{
		"the last two OSDs": {
			positions:            [2]int{1, 2},
			reproducesOnAffected: false,
		},
		"the first two OSDs": {
			positions:            [2]int{0, 1},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testOKToStop(t, c) })
	}
}

func testOKToStop(t *testing.T, c stopCase) {
	// Given a placement group with three copies and min_size 2 (setup.yaml), of which each
	// OSD alone may stop. Only this pool limits a stop, because .mgr gets a copy on each of
	// the four OSDs.
	lab := harness.Start(t)
	lab.Exec("ceph", "osd", "pool", "set", ".mgr", "size", "4")
	lab.Exec("ceph", "osd", "pool", "set", ".mgr", "min_size", "2")
	waitCopies(lab, ".mgr", 4)
	lab.WaitClean(lab.Site)
	acting := actingSet(lab, "tc-pool", 3)
	for _, osd := range acting {
		requireSafe(t, okToStop(lab, osd))
	}

	// When the manager is asked for two of the OSDs, which then stop.
	first, second := acting[c.positions[0]], acting[c.positions[1]]
	got := okToStop(lab, first, second)
	stopOSDs(lab, first, second)
	waitInactive(lab, "tc-pool")

	// Then the manager has refused the stop, because it makes the placement group inactive.
	// The defect is reproduced if it has called the stop safe.
	if !c.reproducesOnAffected {
		requireRefused(t, got)
		return
	}
	switch {
	case got.Safe:
		lab.Reproduced("ceph osd ok-to-stop calls the stop of two OSDs safe that makes a placement group inactive")
	case got.Refused:
		lab.NotReproduced()
	default:
		t.Fatalf("the stop is neither safe nor refused: %+v", got)
	}
}
