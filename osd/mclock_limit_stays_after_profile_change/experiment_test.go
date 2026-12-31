package mclock_limit_stays_after_profile_change

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type removalCase struct {
	// options is the order in which the options of the custom profile are removed.
	options []string
	// limited tells whether the recovery must stop at the limit in a version without the
	// defect.
	limited bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestRemoval removes a custom mClock profile and its settings of the recovery.
func TestRemoval(t *testing.T) {
	for name, c := range map[string]removalCase{
		"none": {
			options:              nil,
			limited:              true,
			reproducesOnAffected: false,
		},
		"profile last": {
			options:              []string{limitOption, reservationOption, profileOption},
			limited:              false,
			reproducesOnAffected: false,
		},
		"profile first": {
			options:              []string{profileOption, limitOption, reservationOption},
			limited:              false,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRemoval(t, c) })
	}
}

func testRemoval(t *testing.T, c removalCase) {
	// Given OSDs with the profile "custom", which has a very low limit and reservation for
	// the recovery.
	const objects = 128
	lab := harness.Start(t)
	writeObjects(lab, objects)
	original := readAllSettings(lab)
	useCustomLimit(lab)

	// When all options are removed, so the OSDs report the values from before, and the
	// objects then need a third copy.
	removeOptions(lab, original, c.options...)
	missing := recoverThirdCopy(lab)

	// Then the recovery ends within a minute, unless the limit is still set. The defect is
	// reproduced if at least half of the copies are missing without a limit, because the
	// scheduler still has the removed one.
	limited := missing >= objects/2
	switch {
	case missing > 0 && !limited:
		t.Fatalf("the recovery neither ends nor stops: %d copies are missing", missing)
	case !c.reproducesOnAffected:
		if limited != c.limited {
			t.Fatalf("control not established: %d copies are missing", missing)
		}
	case limited:
		lab.Reproduced("the recovery keeps the limit of the removed custom profile")
	default:
		lab.NotReproduced()
	}
}
