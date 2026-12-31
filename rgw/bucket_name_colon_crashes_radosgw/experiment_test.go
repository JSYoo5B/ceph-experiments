package bucket_name_colon_crashes_radosgw

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestBucketNameColon asks for the location of the bucket "a:", which names a tenant
// without a bucket.
func TestBucketNameColon(t *testing.T) {
	// Given a gateway that returns the location of a bucket and refuses that of a missing
	// one.
	lab := harness.Start(t)
	createBucket(lab, "/tc-colon")
	requireFound(t, getLocation(lab, "/tc-colon"))
	requireNoSuchBucket(t, getLocation(lab, "/tc-missing"))

	// When the location of "a:" is requested.
	answer := getLocation(lab, "/a:")
	gateway := readGateway(lab, answer.Lost)
	next := getLocation(lab, "/tc-colon")

	// Then the gateway refuses the name and still answers for the bucket. The defect is
	// reproduced if it crashes instead.
	switch {
	case answer.Lost && gateway.segfaulted() && next.Lost:
		lab.Reproduced("the gateway crashed with a segmentation fault and the request got no answer")
	case answer.invalidName() && gateway.works() && next.found():
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway failed in another way: the answer %+v, %+v, the next answer %+v", answer, gateway, next)
	}
}
