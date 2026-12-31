package secondary_zone_user_keys_invalid

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type createCase struct {
	// zone gets the request to create the user. The first zone is the metadata master.
	zone string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestUserKeys creates a user with the admin API of one of two zones and uses the keys in the
// answer.
func TestUserKeys(t *testing.T) {
	// The cases share the clusters: each has its own administrator and user, and none changes
	// the zones.
	lab := harness.Start(t)
	for name, c := range map[string]createCase{
		"the first zone creates the user": {
			zone:                 "first",
			reproducesOnAffected: false,
		},
		"the second zone creates the user": {
			zone:                 "second",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCreate(t, lab.In(t), c) })
	}
}

func testCreate(t *testing.T, lab *harness.Lab, c createCase) {
	// Given an administrator that both zones know.
	admin := createAdministrator(lab, "tc-admin-of-"+c.zone)
	waitLogin(lab, "second", admin)

	// When the administrator creates a user without naming keys. The second zone forwards the
	// request to the first one, and gets the user back with the metadata.
	returned := createUserWithAdminAPI(lab, c.zone, admin, "tc-from-"+c.zone)
	stored := readStoredKeys(lab, "tc-from-"+c.zone)
	waitLogin(lab, "second", stored)

	// Then the returned keys are the stored ones, and both zones accept them. The defect is
	// reproduced if they are others that both zones refuse.
	got := result{
		Stored: returned == stored,
		First:  login(lab, "first", returned),
		Second: login(lab, "second", returned),
	}
	if !c.reproducesOnAffected {
		requireValid(t, got)
		return
	}
	switch got {
	case refused:
		lab.Reproduced("the second zone returned keys that both zones refuse")
	case valid:
		lab.NotReproduced()
	default:
		t.Fatalf("the returned keys are neither the stored ones nor refused: %+v", got)
	}
}
