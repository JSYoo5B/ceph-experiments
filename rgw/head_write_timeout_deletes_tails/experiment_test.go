package head_write_timeout_deletes_tails

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type uploadCase struct {
	stopHeadOSD  bool
	uploadStatus int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestHeadWriteTimeout uploads an object whose head and data are on different OSDs.
func TestHeadWriteTimeout(t *testing.T) {
	for name, c := range map[string]uploadCase{
		"the head OSD keeps running": {
			stopHeadOSD: false, uploadStatus: http.StatusOK,
			reproducesOnAffected: false,
		},
		"the head OSD stops until the upload times out": {
			stopHeadOSD: true, uploadStatus: http.StatusRequestTimeout,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUpload(t, c) })
	}
}

func testUpload(t *testing.T, c uploadCase) {
	// Given a gateway that gives up on an OSD after 10 seconds (setup.yaml), and two
	// OSDs: one has the head objects of the uploads, the other one has their data.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	requireStatus(t, upload(lab, "before"), http.StatusOK)
	headOSD := separateHeadsFromData(lab)
	waitObjects(lab, headPool, "_before", 1)
	waitObjects(lab, dataPool, "_before", 0)

	// When an object is uploaded. If the OSD with the heads stops meanwhile, the gateway
	// gives up, and the OSD writes the head as soon as it goes on.
	resume := func() {}
	if c.stopHeadOSD {
		resume = pauseOSD(lab, headOSD)
	}
	status := upload(lab, "object")
	resume()
	requireStatus(t, status, c.uploadStatus)
	waitObjects(lab, headPool, "_object", 1)

	// Then the defect is reproduced if only the head of the object is left, and not
	// reproduced if the object still has its data.
	got := read(lab, "object")
	if !c.reproducesOnAffected {
		requireIntact(t, got)
		return
	}
	switch got {
	case dataMissing:
		lab.Reproduced("the object is there, but its data is missing")
	case intact:
		lab.NotReproduced()
	default:
		t.Fatalf("the object neither is intact nor lacks only its data: %+v", got)
	}
}
