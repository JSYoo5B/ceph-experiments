package zonegroup_redirect_endpoint

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRedirectToOtherZonegroup asks each of two gateways for a bucket of the zonegroup of the
// other one.
func TestRedirectToOtherZonegroup(t *testing.T) {
	// Given a realm of two zonegroups that advertise different endpoints, each with a bucket.
	// Both gateways know to which zonegroup each bucket belongs, and redirect no request for
	// a bucket that does not exist.
	lab := harness.Start(t)
	us, eu := readZonegroups(lab, "us", "eu")
	us.waitForUser(lab)
	eu.waitForUser(lab)
	us.createBucketWithObject(lab, "tc-redirect-us")
	eu.createBucketWithObject(lab, "tc-redirect-eu")
	for _, asked := range []zonegroup{us, eu} {
		asked.waitForLocation(lab, "tc-redirect-us", us)
		asked.waitForLocation(lab, "tc-redirect-eu", eu)
		asked.requireNoSuchBucket(lab, "tc-redirect-absent")
	}

	// When each gateway is asked for an object and a listing of the bucket in the other
	// zonegroup. It answers with a redirect, which the client does not follow.
	targets := []string{
		eu.redirectTarget(lab, us, "/tc-redirect-us/object"),
		eu.redirectTarget(lab, us, "/tc-redirect-us?list-type=2&prefix=obj"),
		us.redirectTarget(lab, eu, "/tc-redirect-eu/object"),
		us.redirectTarget(lab, eu, "/tc-redirect-eu?list-type=2&prefix=obj"),
	}

	// Then all redirects name the endpoint of the zonegroup with the bucket. The defect is
	// reproduced if all name the endpoint of the gateway that was asked.
	switch {
	case all(targets, targetReceiver):
		lab.Reproduced("a gateway answers a request for a bucket of the other zonegroup with a redirect to itself")
	case all(targets, targetOwner):
		lab.NotReproduced()
	default:
		t.Fatalf("the redirects do not agree on the zonegroup: %q", targets)
	}
}
