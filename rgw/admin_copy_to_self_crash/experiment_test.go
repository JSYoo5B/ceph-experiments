package admin_copy_to_self_crash

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCopyToSelf copies an object onto itself, as a system user and without a change of
// its metadata.
func TestCopyToSelf(t *testing.T) {
	// Given an ordinary and a system user with an object each. The gateway refuses a copy of
	// the first object onto itself, and the system user can copy its object to another key.
	lab := harness.Start(t)
	ordinary, system := lab.S3, createSystemUser(lab)
	store(lab, ordinary, "/tc-user", "/object")
	store(lab, system, "/tc-system", "/object")
	requireRefused(t, copyObject(lab, ordinary, "/tc-user/object", "/tc-user/object"))
	requireMade(t, copyObject(lab, system, "/tc-system/object", "/tc-system/other"))

	// When the system user copies its object onto itself.
	copied := copyObject(lab, system, "/tc-system/object", "/tc-system/object")
	gateway := readGateway(lab, copied.Lost)
	object := get(lab, system, "/tc-system/object")

	// Then the gateway makes or refuses the copy and keeps the object. The defect is
	// reproduced if it crashes instead.
	switch {
	case copied.Lost && gateway.segfaulted() && object.Lost:
		lab.Reproduced("the gateway crashed with a segmentation fault and the copy got no answer")
	case (copied.made() || copied.refused()) && gateway.works() && object.intact():
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway failed in another way: the copy %+v, %+v, the object %+v", copied, gateway, object)
	}
}
