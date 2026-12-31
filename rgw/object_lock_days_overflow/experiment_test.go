package object_lock_days_overflow

import (
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type retentionCase struct {
	bucket string
	// days is the default retention of the bucket.
	days int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestObjectLockDays deletes a version that the default retention of its bucket protects.
func TestObjectLockDays(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and none changes the
	// cluster.
	lab := harness.Start(t)
	for name, c := range map[string]retentionCase{
		"ten days": {
			bucket: "tc-lock-near", days: 10,
			reproducesOnAffected: false,
		},
		// The seconds of 25000 days need more than 31 bits. The retention ends before 2106,
		// where another defect cuts the date.
		"25000 days": {
			bucket: "tc-lock-far", days: 25000,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRetention(lab.In(t), c) })
	}
}

func testRetention(lab *harness.Lab, c retentionCase) {
	// Given a bucket with object lock, whose default rule protects each new version in
	// compliance mode.
	createLockedBucket(lab, c.bucket)
	setDefaultRetention(lab, c.bucket, "COMPLIANCE", c.days)

	// When a version is stored and then deleted by its ID.
	stored := time.Now()
	version := storeVersion(lab, c.bucket)
	until := readRetention(lab, version, "COMPLIANCE")
	deletion := deleteVersion(lab, version)
	exists := versionExists(lab, version)

	// Then the deletion is refused, because the retention ends so many days after the
	// upload. The defect is reproduced if it ended by the time of the upload, and the version
	// is gone. The wrong date itself differs between processors, because it follows from the
	// conversion of a negative number. The clocks may differ by a minute.
	kept := near(until, stored.Add(time.Duration(c.days)*24*time.Hour), time.Minute) && deletion == refused && exists
	lab.T.Logf("stored %s, locked until %s, deletion %+v, exists %t", stored, until, deletion, exists)
	if !c.reproducesOnAffected {
		requireKept(lab.T, kept)
		return
	}
	switch {
	case kept:
		lab.NotReproduced()
	case until.Before(stored.Add(time.Minute)) && deletion.Status == http.StatusNoContent && !exists:
		lab.Reproduced("the default retention of 25000 days ended by the time of the upload, and the version in compliance mode was deleted")
	default:
		lab.T.Fatalf("the version was neither kept for %d days nor deleted after a wrong date: locked until %s, deletion %+v, exists %t", c.days, until, deletion, exists)
	}
}
