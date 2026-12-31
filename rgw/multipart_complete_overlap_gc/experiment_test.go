package multipart_complete_overlap_gc

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type completionCase struct {
	// completeAgain sends the completion a second time while the first one still waits.
	completeAgain bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestSlowCompletion completes a multipart upload while the OSD with the bucket index is
// paused, so that the completion takes longer than its lock.
func TestSlowCompletion(t *testing.T) {
	for name, c := range map[string]completionCase{
		"the client completes the upload once": {
			completeAgain:        false,
			reproducesOnAffected: false,
		},
		"the client completes the upload again": {
			completeAgain:        true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testSlowCompletion(t, c) })
	}
}

func testSlowCompletion(t *testing.T, c completionCase) {
	// Given a gateway that locks an upload for 120 seconds during its completion
	// (setup.yaml), and an OSD that has only the bucket index. An upload that is completed
	// without a pause is intact.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	before := startUpload(lab, "before")
	requireStatus(t, sendCompletion(lab, before).wait().status, http.StatusOK)
	collectGarbage(lab)
	requireIntact(t, download(lab, before))
	indexOSD := separateIndex(lab)
	u := startUpload(lab, "object")

	// When the client completes the upload during a pause of this OSD, and sends the same
	// request again after the lock of the first one has expired. A second completion that
	// gets the lock also waits for the OSD, and another one is refused at once.
	resume := pauseOSD(lab, indexOSD)
	first := sendCompletion(lab, u)
	time.Sleep(125 * time.Second)
	var second *completion
	refused := false
	if c.completeAgain {
		second = sendCompletion(lab, u)
		refused = second.endsWithin(15*time.Second) && second.wait().isInProgress()
	}
	firstEnded := first.endsWithin(0)
	resume()
	if firstEnded {
		t.Fatal("condition not established: the first completion ended during the pause")
	}
	firstStatus, secondStatus := first.wait().status, 0
	if c.completeAgain {
		secondStatus = second.wait().status
	}
	collectGarbage(lab)
	got := download(lab, u)

	// Then the object is intact. The defect is reproduced if both completions succeed, and
	// the second one has sent the data to the garbage collection. If both succeed without
	// harm, the second one can have started too late, which shows nothing.
	if !c.reproducesOnAffected {
		requireStatus(t, firstStatus, http.StatusOK)
		requireIntact(t, got)
		return
	}
	t.Logf("completions: %d and %d, refused during the pause: %t, download: %+v", firstStatus, secondStatus, refused, got)
	switch {
	case firstStatus == http.StatusOK && secondStatus == http.StatusOK && !refused && got.Status == http.StatusNotFound:
		lab.Reproduced("the second completion has deleted the data of the object")
	case firstStatus == http.StatusOK && secondStatus == http.StatusInternalServerError && refused && got == intact:
		lab.NotReproduced()
	default:
		t.Fatalf("the completions have the statuses %d and %d, the second one was refused during the pause: %t, and the download: %+v", firstStatus, secondStatus, refused, got)
	}
}
