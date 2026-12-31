package force_promote_user_snap_crash

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	plain    = pool + "/plain"
	withUser = pool + "/user"
)

// TestForcedPromotion promotes the copy of a mirrored image that has a snapshot of the user
// before an incomplete mirror snapshot.
func TestForcedPromotion(t *testing.T) {
	// Given two images that the mirror has copied to the destination, and a snapshot of the
	// user on one of them. All follows in one pair of clusters, because the images need the
	// same preparation, which stops the mirror.
	lab := harness.Start(t)
	createMirroredImage(lab, plain)
	createMirroredImage(lab, withUser)
	onSource(lab, "snap", "create", "--no-progress", withUser+"@"+userSnapshot)
	// The next mirror snapshot of both images stays incomplete on the destination, because the
	// mirror can read the snapshot, but not the new data in the other pool.
	writeNewData(lab, plain)
	writeNewData(lab, withUser)
	stopReads(lab, dataPool)
	onSource(lab, "mirror", "image", "snapshot", plain)
	onSource(lab, "mirror", "image", "snapshot", withUser)
	waitIncomplete(lab, plain, false)
	waitIncomplete(lab, withUser, true)
	stopReceiver(lab)
	waitIncomplete(lab, plain, false)
	waitIncomplete(lab, withUser, true)
	// As the control, the copy without a snapshot of the user can be promoted.
	complete := hashLastMirrorSnapshot(lab, plain)
	requirePromoted(t, forcePromote(lab, plain), readImage(lab, plain), complete)

	// When the copy with the snapshot of the user is promoted.
	complete = hashLastMirrorSnapshot(lab, withUser)
	exit := forcePromote(lab, withUser)

	// Then it is primary and has the data of its last complete mirror snapshot. The defect is
	// reproduced if a signal ends rbd. Its exit code is then 128 and the number of the signal:
	// 6 for an uncaught exception or 11 for an invalid address.
	got := readImage(lab, withUser)
	switch {
	case (exit == 128+6 || exit == 128+11) && !got.Primary:
		lab.Reproduced("rbd crashes at a snapshot of the user during a forced promotion")
	case exit == 0 && got.Primary && got.Hash == complete:
		lab.NotReproduced()
	default:
		t.Fatalf("the promotion has the exit code %d, and the image is %+v, want the hash %s", exit, got, complete)
	}
}
