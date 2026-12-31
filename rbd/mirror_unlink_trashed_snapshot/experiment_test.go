package mirror_unlink_trashed_snapshot

import (
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestUnlinkFromTrashedSnapshot removes a mirror snapshot from the primary image before the
// receiver has unlinked itself from it, while a clone keeps the snapshot in the trash.
func TestUnlinkFromTrashedSnapshot(t *testing.T) {
	// Given a mirrored image and a snapshot of it that the receiver has copied. The receiver
	// stays linked to the snapshot, because its next copy starts from there. A clone holds the
	// snapshot, so its removal only moves it to the trash.
	lab := harness.Start(t)
	source := lab.RBDMirror.Source.Client
	logUnlinks(lab)
	createMirroredImage(lab, payload(11))
	trashed := writeAndSnapshot(lab, payload(12))
	waitForData(lab, payload(12))
	waitForCompleteCopy(lab, trashed)
	requireReceiverLinked(lab, trashed)
	id := strconv.FormatUint(trashed.ID, 10)
	lab.ExecIn(source, "rbd", "clone", "--rbd-default-clone-format", "2", "--snap-id", id, image, pool+"/holder")
	lab.ExecIn(source, "rbd", "snap", "rm", "--snap-id", id, image)
	requireTrashed(lab, trashed)

	// When the receiver has copied the next snapshot and unlinks itself from the one in the
	// trash.
	writeAndSnapshot(lab, payload(13))
	waitForUnlink(lab, trashed)

	// Then the unlink skips the trashed snapshot. The defect is reproduced if it refuses the
	// snapshot and the replay of the image fails with EINVAL. A later write is copied on every
	// version, because the receiver starts the replay again. The log is complete only after it.
	requireTrashed(lab, trashed)
	writeAndSnapshot(lab, payload(14))
	waitForData(lab, payload(14))
	switch got := readUnlink(lab, trashed); {
	case got.refused():
		lab.Reproduced("the unlink request refused the trashed snapshot as not a mirror snapshot, and the snapshot replayer failed with EINVAL")
	case got.skipped():
		lab.NotReproduced()
	default:
		t.Fatalf("the log neither has a refused nor a skipped unlink from the snapshot %d: %+v", trashed.ID, got)
	}
}
