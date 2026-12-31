package mirror_demote_restart

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

const (
	resumed = pool + "/resumed"
	removed = pool + "/removed"
)

// TestRestartDuringDemotion kills the receiver of a mirror while it copies the snapshots of
// a demotion, and starts it again.
func TestRestartDuringDemotion(t *testing.T) {
	// Given two images that the receiver has copied to the destination. Then the source
	// gets new content, which no snapshot has yet, and the link to the receiver becomes so
	// slow that the copy of an image takes more than a minute.
	lab := harness.Start(t)
	createMirroredImage(lab, resumed)
	createMirroredImage(lab, removed)
	slowLink := limitReceiver(lab, 2*fault.MegabitPerSecond)
	writeNewContent(lab, resumed)
	writeNewContent(lab, removed)

	// When the source demotes both images, and the receiver is killed while it copies the
	// demotion snapshots. One image is removed from the source before the receiver starts
	// again at full speed.
	demote(lab, resumed)
	demote(lab, removed)
	waitForIncompleteCopy(lab, resumed)
	waitForIncompleteCopy(lab, removed)
	killReceiver(lab)
	stopped := requireIncompleteCopy(lab, resumed)
	requireIncompleteCopy(lab, removed)
	removeFromSource(lab, removed)
	restoreLink(lab, slowLink)
	startReceiver(lab)

	// Then the receiver completes the copy of the one image and removes the other from the
	// destination. The defect is reproduced if it has done neither after five minutes.
	got := waitForReceiver(lab, resumed, stopped, removed)
	requireReceiverRuns(lab)
	switch {
	case !got.copyCompleted && !got.replicaRemoved:
		lab.Reproduced("the interrupted demotion copy remains incomplete, and the replica of the removed primary is still listed")
	case got.copyCompleted && got.replicaRemoved:
		lab.NotReproduced()
	default:
		t.Fatalf("the receiver has done only a part of its work: %+v", got)
	}
}
