package abort_during_complete_removes_tail_data

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type completionCase struct {
	abortMeanwhile bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestCompletion completes a multipart upload while the OSD with its data is paused.
func TestCompletion(t *testing.T) {
	for name, c := range map[string]completionCase{
		"nobody aborts the upload": {
			abortMeanwhile:       false,
			reproducesOnAffected: false,
		},
		"a client aborts the upload meanwhile": {
			abortMeanwhile:       true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCompletion(t, c) })
	}
}

func testCompletion(t *testing.T, c completionCase) {
	// Given an OSD that only has the data of the objects, and an upload whose only part of
	// 5 MiB is there. An upload that is completed without a pause can be read.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	before := startUpload(lab, "before")
	requireStatus(t, "completion", <-sendCompletion(lab, before), http.StatusOK)
	requireIntact(t, download(lab, before))
	dataOSD := separateData(lab)
	upload := startUpload(lab, "object")

	// When the upload is completed while the OSD is paused, so that the completion waits
	// for the write of the head object. The abort comes three seconds later. It is over
	// before the OSD goes on, and the completion is not.
	resume := pauseOSD(lab, dataOSD)
	completion := sendCompletion(lab, upload)
	time.Sleep(3 * time.Second)
	aborted := noAnswer
	if c.abortMeanwhile {
		aborted = waitForAnswer(sendAbort(lab, upload), 30*time.Second)
	}
	completedInPause := len(completion) > 0
	resume()
	requireWaited(t, completedInPause)
	completed := <-completion

	// Then the object has its data after the garbage collection. The defect is reproduced
	// if the abort has succeeded too and the data is gone, and not reproduced if the abort
	// was refused, because the completion has the lock on the upload.
	collectGarbage(lab)
	got := download(lab, upload)
	requireStatus(t, "completion", completed, http.StatusOK)
	if !c.reproducesOnAffected {
		requireIntact(t, got)
		return
	}
	switch {
	case aborted == http.StatusNoContent && got == dataMissing:
		lab.Reproduced("the abort has deleted the data of the completed object")
	case aborted == http.StatusConflict && got == intact:
		lab.NotReproduced()
	default:
		t.Fatalf("the abort has the status %d, and the object is: %+v", aborted, got)
	}
}
