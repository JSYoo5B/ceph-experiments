package replication_writes_unowned_bucket

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestReplicationIntoForeignBucket replicates the bucket of one user into a private bucket of
// another user.
func TestReplicationIntoForeignBucket(t *testing.T) {
	// Given two zones that only replicate what a bucket asks for. "tc-a" has two sources and
	// a destination. "tc-b" has a private bucket, into which "tc-a" cannot write.
	lab := harness.Start(t)
	allowReplication(lab)
	a, b := createUser(lab, "tc-a"), createUser(lab, "tc-b")
	createBucket(lab, a.first, "tc-source-foreign")
	createBucket(lab, a.first, "tc-source-owned")
	createBucket(lab, a.first, "tc-owned")
	createBucket(lab, b.first, "tc-foreign")
	waitForBucket(lab, a.second, "tc-owned")
	waitForBucket(lab, b.second, "tc-foreign")
	requireDenied(t, put(lab, a.second, "/tc-foreign/direct", "data"))

	// When "tc-a" replicates one source into this bucket and the other one into its own
	// destination. Nothing tells when the second zone applies this, so an object is stored in
	// both sources every ten seconds, until it is in the own destination and then for two
	// more minutes, unless it arrives in the foreign bucket.
	replicate(lab, a.first, "tc-source-foreign", "tc-foreign")
	replicate(lab, a.first, "tc-source-owned", "tc-owned")
	waitForSync(lab)
	sources := []string{"tc-source-foreign", "tc-source-owned"}
	storeUntilArrived(lab, a.first, sources, "object", 5*time.Minute, a.second, "tc-owned")
	requireOnly(t, list(lab, a.second, "tc-owned"), "object")
	storeUntilArrived(lab, a.first, sources, "object", 2*time.Minute, b.second, "tc-foreign")

	// Then the bucket of "tc-b" is still empty. The defect is reproduced if it has the object.
	switch got := list(lab, b.second, "tc-foreign"); {
	case got.has("object"):
		lab.Reproduced("the replication writes into a private bucket of another user")
	case got.empty():
		lab.NotReproduced()
	default:
		t.Fatalf("the bucket of the other user is neither empty nor has only the object: %+v", got)
	}
}
