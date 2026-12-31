package failed_full_sync_not_retried

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type syncCase struct {
	// fails lets the sync of all objects fail until the full sync has ended.
	fails bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestFullSync lets the second zone sync a bucket of the first one from the beginning.
func TestFullSync(t *testing.T) {
	for name, c := range map[string]syncCase{
		"without failures": {fails: false, reproducesOnAffected: false},
		"with failures":    {fails: true, reproducesOnAffected: true},
	} {
		t.Run(name, func(t *testing.T) { testFullSync(t, c) })
	}
}

func testFullSync(t *testing.T, c syncCase) {
	// Given a bucket whose objects were written while the gateway of the second zone was
	// down. The first zone logs a change again when its window of 30 seconds ends, so the
	// test waits for this. No later entry then starts another sync of the bucket.
	const objects = 30
	lab := harness.Start(t)
	createBucket(lab)
	stopGateway(lab, "second")
	writeObjects(lab, objects)
	time.Sleep(time.Minute)

	// When the second zone starts its data sync from the beginning, and the failures end as
	// soon as the full sync has.
	admin(lab, "second", "data", "sync", "init", "--source-zone", "first")
	if c.fails {
		failSync(lab)
	}
	startGateway(lab, "second")
	waitIncremental(lab)
	if c.fails {
		if got, errors := countObjects(lab), countErrors(lab); got != 0 || errors == 0 {
			t.Fatalf("condition not established: the second zone has %d objects and %d errors", got, errors)
		}
		allowSync(lab)
	}
	got := waitObjects(lab, objects)

	// Then the second zone gets all objects. The defect is reproduced if it gets none before
	// an administrator syncs the bucket by hand.
	switch {
	case got == objects:
		if c.reproducesOnAffected {
			lab.NotReproduced()
		}
	case got == 0 && c.reproducesOnAffected:
		admin(lab, "second", "bucket", "sync", "run", "--bucket", bucket, "--source-zone", "first")
		if got := countObjects(lab); got != objects {
			t.Fatalf("condition not established: the sync by hand gives %d objects", got)
		}
		lab.Reproduced("a bucket that failed in the full sync is not synced again")
	default:
		t.Fatalf("the second zone gets %d of %d objects", got, objects)
	}
}
