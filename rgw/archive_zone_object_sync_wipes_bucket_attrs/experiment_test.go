package archive_zone_object_sync_wipes_bucket_attrs

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestFirstObjectInArchiveZone stores the first object of a bucket that has a policy and
// tags, and waits until it arrives in an archive zone.
func TestFirstObjectInArchiveZone(t *testing.T) {
	// Given a zone and an archive zone. Both have a bucket with tags and with a policy that
	// denies one user to read its objects, and both know this user.
	lab := harness.Start(t)
	first, archive := lab.S3Client(lab.Zone("first").Gateway), makeArchiveZone(lab)
	denied := createUser(lab, "tc-denied")
	put(lab, first, bucket, "", nil)
	waitForGet(lab, archive, bucket)
	put(lab, first, bucket+"?policy", denyReadPolicy, nil)
	put(lab, first, bucket+"?tagging", tags, nil)
	waitForGet(lab, archive, bucket+"?policy")
	waitForGet(lab, archive, bucket+"?tagging")
	waitForGet(lab, as(denied, archive), "/")

	// When the first object of the bucket is stored and reaches the archive zone. Everybody
	// could read it without the policy.
	put(lab, first, bucket+"/object", "data", http.Header{"X-Amz-Acl": {"public-read"}})
	waitForGet(lab, archive, bucket+"/object")

	// Then the bucket keeps its policy and tags in both zones. The defect is reproduced if
	// they are gone in the archive zone, so that the user can read the object there.
	requireKept(t, readBucket(lab, first, denied))
	switch got := readBucket(lab, archive, denied); got {
	case lost:
		lab.Reproduced("the bucket has no policy and tags in the archive zone, and the denied user can read the object there")
	case kept:
		lab.NotReproduced()
	default:
		t.Fatalf("the bucket in the archive zone has neither kept nor lost both: %+v", got)
	}
}
