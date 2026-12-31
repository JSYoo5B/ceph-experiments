package datalog_add_entry_deadlock

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type uploadCase struct {
	// uploads is the number of uploads at the same time. The gateway has four threads.
	uploads int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestUploadsDuringPauseOfDataLog uploads objects while the gateway cannot write its data
// log.
func TestUploadsDuringPauseOfDataLog(t *testing.T) {
	for name, c := range map[string]uploadCase{
		"one upload": {
			uploads:              1,
			reproducesOnAffected: false,
		},
		"more uploads than the gateway has threads": {
			uploads:              12,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUploads(t, c) })
	}
}

func testUploads(t *testing.T, c uploadCase) {
	// Given a gateway that writes a data log for another zone, and an OSD that has only the
	// pool of the logs. The indexes and the data of the buckets are on another OSD.
	lab := harness.Start(t)
	client := lab.S3Client(lab.Zone("first").Gateway)
	createBucket(lab, client, "/tc-first")
	requireStatus(t, send(lab, client, http.MethodPut, "/tc-first/object", "data"), http.StatusOK)
	logOSD := separateLogs(lab)
	createBucket(lab, client, "/tc-bucket")

	// When the OSD with the logs is paused for ten seconds, and meanwhile the uploads of one
	// object arrive. They all need an entry for the same shard of the bucket.
	resume := pauseOSD(lab, logOSD)
	uploads := startUploads(lab, client, "/tc-bucket/object", c.uploads)
	time.Sleep(10 * time.Second)
	endedEarly := len(uploads)
	resume()
	requireNoneEnded(t, endedEarly)
	requireLogsWritable(lab)
	got := waitUploads(lab, uploads)
	next := send(lab, client, http.MethodGet, "/tc-bucket", "")

	// Then the gateway answers all uploads and also the next request. The defect is
	// reproduced if it still runs but never answers any of them.
	requireLogsWritable(lab)
	requireLogsSeparate(lab)
	requireGatewayRunning(lab)
	if !c.reproducesOnAffected {
		requireAllSucceeded(t, got, next)
		return
	}
	switch {
	case got.all(silent) && next == silent:
		lab.Reproduced("the gateway has no thread left and does not answer any more")
	case got.all(http.StatusOK) && next == http.StatusOK:
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway answers only a part of the requests: uploads %v, next request %d", got, next)
	}
}
