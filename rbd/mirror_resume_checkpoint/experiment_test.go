package mirror_resume_checkpoint

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

// TestResumedCopy kills the receiver of a mirror while it copies a snapshot, and lets it
// complete the copy after a restart.
func TestResumedCopy(t *testing.T) {
	// Given an image with 64 objects of 256 KiB that the receiver has copied to the
	// destination.
	lab := harness.Start(t)
	old := payload(51)
	createMirroredImage(lab, old)

	// When every object is written again, and the receiver is killed while it copies them at
	// about one object a second. It has then saved a checkpoint of at least eight copied
	// objects, and the object at the checkpoint is still old. The same receiver completes the
	// copy at full speed. The kill can come too late for this object, so there are three
	// attempts, each with a new snapshot.
	var checkpoint uint64
	var copied objects
	for attempt := 1; ; attempt++ {
		latest := payload(70 + attempt)
		slowLink := limitReceiver(lab, 2*fault.MegabitPerSecond)
		snapshot := writeAndSnapshot(lab, latest)
		waitForCheckpoint(lab, snapshot, 8, old, latest)
		killReceiver(lab)
		stopped := requireIncompleteCopy(lab, snapshot)
		atKill := readObjects(lab, old, latest)
		restoreLink(lab, slowLink)
		startReceiver(lab)
		waitForCompleteCopy(lab, stopped)
		checkpoint, copied = stopped.Namespace.LastCopiedObject, readObjects(lab, old, latest)
		tooLate := checkKill(checkpoint, atKill)
		if tooLate == nil {
			break
		}
		t.Logf("attempt %d: %v", attempt, tooLate)
		requireAllNew(t, copied)
		if attempt == 3 {
			t.Fatal("condition not established: no kill met the copy of the object at the checkpoint")
		}
		old = latest
	}

	// Then the completed copy has all new objects, and a planned failover works. The defect is
	// reproduced if only the object at the checkpoint is old, because the receiver has resumed
	// behind it.
	t.Logf("checkpoint %d, objects after the resumed copy: %s", checkpoint, copied)
	switch {
	case copied.onlyOld(checkpoint):
		lab.Reproduced("the object at the checkpoint has the data of the previous snapshot after the resumed copy completed")
	case copied.allNew():
		requireFailback(lab)
		lab.NotReproduced()
	default:
		t.Fatalf("other objects than the one at the checkpoint %d are not new: %s", checkpoint, copied)
	}
}
