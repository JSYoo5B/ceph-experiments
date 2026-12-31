package tag_missing_role_segfault

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestTagMissingRole tags a role that does not exist as an administrator.
func TestTagMissingRole(t *testing.T) {
	// Given a role, a user with the admin flag and one without it. Both may manage roles. The
	// administrator can tag the role, and the other user is told that a role does not exist.
	lab := harness.Start(t)
	admin := createUser(lab, "tc-admin", "--admin", "--caps", "roles=*")
	user := createUser(lab, "tc-user", "--caps", "roles=*")
	createRole(lab, admin, "tc-role")
	requireTagged(t, tagRole(lab, admin, "tc-role"))
	requireNoSuchRole(t, tagRole(lab, user, "tc-missing"))

	// When the administrator tags a role that does not exist.
	answer := tagRole(lab, admin, "tc-missing")
	gateway := readGateway(lab, answer.Lost)
	next := tagRole(lab, admin, "tc-role")

	// Then the gateway answers that there is no such role and goes on. The defect is
	// reproduced if it crashes instead.
	switch {
	case answer.Lost && next.Lost && !gateway.Running && gateway.hasSegmentationFault():
		lab.Reproduced("the gateway crashed with a segmentation fault and the request got no answer")
	case answer == noSuchRole && next == tagged && gateway.Running && gateway.Crash == "":
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway neither crashed nor refused the request for its role: %+v, %+v, next request %+v", answer, gateway, next)
	}
}
