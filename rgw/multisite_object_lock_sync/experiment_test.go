package multisite_object_lock_sync

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestDefaultRetention gives a bucket a default retention in one zone and reads it in the
// other one.
func TestDefaultRetention(t *testing.T) {
	// Given a bucket with object lock, which has no default retention yet, and a plain bucket
	// as the control. Both zones have them, and an object has reached the destination.
	lab := harness.Start(t)
	source, destination := zoneOf(lab, "source"), zoneOf(lab, "destination")
	source.createBucket("tc-lock", http.Header{"X-Amz-Bucket-Object-Lock-Enabled": {"true"}})
	source.createBucket("tc-plain", nil)
	waitSynced(lab)
	destination.waitForBucket("tc-lock")
	destination.waitForBucket("tc-plain")
	source.putObject("tc-plain", "canary")
	destination.waitForObject("tc-plain", "canary")
	source.requireVersioning("tc-lock")
	source.requireLock("tc-lock", lockConfig{Enabled: true})

	// When the source gets a default retention, and later another one with a different mode
	// and unit. After each, a bucket that was created later must reach the destination, which
	// then has two more minutes. If the first one does not arrive, there is nothing to replace.
	var want lockConfig
	var got lockRead
	for i, retention := range []lockConfig{
		{Enabled: true, Mode: "GOVERNANCE", Days: 1},
		{Enabled: true, Mode: "COMPLIANCE", Years: 1},
	} {
		want = retention
		source.putLock("tc-lock", want)
		source.requireLock("tc-lock", want)
		later := fmt.Sprintf("tc-later-%d", i+1)
		source.createBucket(later, nil)
		waitSynced(lab)
		destination.waitForBucket(later)
		got = destination.pollLock("tc-lock", want, 2*time.Minute)
		if !got.has(want) {
			break
		}
	}

	// Then the destination has each retention of the source. The defect is reproduced if one is
	// missing there. The source still has it, and the plain bucket has no object lock.
	source.logStoredLock("tc-lock")
	destination.logStoredLock("tc-lock")
	source.requireNoLock("tc-plain")
	destination.requireNoLock("tc-plain")
	source.requireLock("tc-lock", want)
	switch {
	case got.absent():
		lab.Reproduced("the destination zone has no object lock configuration for the bucket")
	case got.isConfig() && !got.has(want):
		lab.Reproduced("the destination zone answers another object lock configuration than the source")
	case got.has(want):
		lab.NotReproduced()
	default:
		t.Fatalf("the destination zone does not answer the object lock configuration: %+v", got)
	}
}
