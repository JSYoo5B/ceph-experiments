package object_lock_date_past_2106

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type lockCase struct {
	bucket      string
	lockedUntil time.Time
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestObjectLockDate deletes a version of an object that is locked until a date.
func TestObjectLockDate(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	for name, c := range map[string]lockCase{
		"locked for three years": {
			bucket: "/tc-lock-near", lockedUntil: time.Now().UTC().AddDate(3, 0, 0).Truncate(time.Second),
			reproducesOnAffected: false,
		},
		// The date needs more than 32 bits of seconds.
		"locked until 2124": {
			bucket: "/tc-lock-far", lockedUntil: time.Date(2124, time.January, 1, 0, 0, 0, 0, time.UTC),
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testLock(lab.In(t), c) })
	}
}

func testLock(lab *harness.Lab, c lockCase) {
	// Given a version of an object that is locked in compliance mode until the date.
	createBucketWithObjectLock(lab, c.bucket)
	version := storeLocked(lab, c.bucket, "COMPLIANCE", c.lockedUntil)
	shown := readLockDate(lab, version, "COMPLIANCE")

	// When its owner deletes the version.
	answer := deleteVersion(lab, version)
	exists := versionExists(lab, version)

	// Then the gateway refuses that and keeps the version. The defect is reproduced if the
	// version has a date in the past and is gone.
	if !c.reproducesOnAffected {
		requireDate(lab.T, shown, c.lockedUntil)
		requireKept(lab.T, answer, exists)
		return
	}
	switch {
	case shown.Before(time.Now()) && answer == deleted && !exists:
		lab.Reproduced("a retention until 2124 is stored as a date in the past, and the version in compliance mode was deleted")
	case shown.Equal(c.lockedUntil) && answer == refused && exists:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the version was neither kept until 2124 nor deleted after a wrapped date: it shows %s, the deletion %+v, exists %t", shown, answer, exists)
	}
}
