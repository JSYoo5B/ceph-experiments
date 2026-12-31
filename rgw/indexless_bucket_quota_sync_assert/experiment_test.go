package indexless_bucket_quota_sync_assert

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestQuotaThreadIndexless uploads an object into a bucket without an index and waits for
// the quota thread of the gateway.
func TestQuotaThreadIndexless(t *testing.T) {
	// Given a gateway whose quota thread handles changed buckets every two seconds
	// (setup.yaml). It goes on after an upload into a bucket with an index. A bucket that is
	// made after the change of the placement has none.
	lab := harness.Start(t)
	createBucket(lab, "tc-indexed")
	requireIndexType(lab, "tc-indexed", normalIndex)
	upload(lab, "tc-indexed")
	requireSyncedAndRunning(t, waitForQuotaThread(lab, "tc-indexed"))
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "zone", "placement", "modify", "--placement-id", "default-placement", "--placement-index-type", "indexless")
	restartGateway(lab)
	createBucket(lab, "tc-indexless")
	requireIndexType(lab, "tc-indexless", noIndex)

	// When an object is stored in the bucket without an index, and the quota thread handles
	// this bucket.
	upload(lab, "tc-indexless")
	gateway := waitForQuotaThread(lab, "tc-indexless")
	requireSynced(t, gateway)
	status := get(lab, "tc-indexless")

	// Then the gateway goes on and returns the object. The defect is reproduced if it aborts,
	// because the thread asks for the number of index shards.
	switch {
	case !gateway.Running && gateway.assertsIndex() && status == noAnswer:
		lab.Reproduced("radosgw aborted when the quota thread handled a bucket without an index")
	case gateway.Running && gateway.Assertion == "" && status == http.StatusOK:
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway failed in another way: %+v, GET %d", gateway, status)
	}
}
