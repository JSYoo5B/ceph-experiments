package ratelimit_set_drops_bucket_attrs

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRateLimitKeepsSettings sets a rate limit for a bucket that has other settings.
func TestRateLimitKeepsSettings(t *testing.T) {
	// Given a bucket with tags, a lifecycle rule and a policy that denies deletions, so that
	// even its owner cannot delete the object in it.
	lab := harness.Start(t)
	createBucketWithObject(lab)
	setPolicyTagsAndLifecycle(lab)
	requireUntouched(t, observe(lab))

	// When radosgw-admin sets a rate limit for the bucket.
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "ratelimit", "set", "--ratelimit-scope", "bucket", "--bucket", bucket, "--max-read-ops", "1024")
	requireReadLimit(lab, 1024)

	// Then the other settings are still there. The defect is reproduced if all are gone and
	// the owner can delete the object.
	switch got := observe(lab); {
	case got.allGone():
		lab.Reproduced("the policy, the tags and the lifecycle of the bucket are gone, and the owner deleted an object that the policy protected")
	case got == untouched:
		lab.NotReproduced()
	default:
		t.Fatalf("the settings are neither all there nor all gone: %+v", got)
	}
}
