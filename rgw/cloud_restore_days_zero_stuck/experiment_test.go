package cloud_restore_days_zero_stuck

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRestoreForZeroDays asks to restore an object from a cloud tier for zero days and then for
// one day.
func TestRestoreForZeroDays(t *testing.T) {
	// Given two objects whose data a lifecycle rule has moved to a cloud tier. A restore for
	// one day brings the data of the first one back.
	lab := harness.Start(t)
	addCloudClass(lab)
	lab.OwnBuckets(bucket)
	upload(lab, "control")
	upload(lab, "object")
	moveToCloud(lab, "control", "object")
	requireAccepted(t, restore(lab, "control", 1))
	requireRestored(t, waitForData(lab, "control"))

	// When the other object is to be restored for zero days and, after the gateway has
	// looked for work several times, for one day.
	zeroDays := restore(lab, "object", 0)
	time.Sleep(20 * time.Second)
	oneDay := restore(lab, "object", 1)

	// Then only the first request is refused. The defect is reproduced if the gateway has
	// accepted it: the object keeps the mark of a restore that goes on, and the second
	// request is refused.
	restored := waitForData(lab, "object")
	ongoing := isBeingRestored(lab, "object")
	switch {
	case zeroDays == http.StatusAccepted && oneDay == http.StatusConflict && !restored && ongoing:
		lab.Reproduced("a restore for zero days prevents every later restore")
	case zeroDays == http.StatusBadRequest && oneDay == http.StatusAccepted && restored && !ongoing:
		lab.NotReproduced()
	default:
		t.Fatalf("the restore for zero days has the status %d and the one for one day %d, restored %t, ongoing %t", zeroDays, oneDay, restored, ongoing)
	}
}
