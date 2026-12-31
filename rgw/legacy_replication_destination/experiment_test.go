package legacy_replication_destination

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	destination = "tc-replication-destination"
	prefix      = "arn:aws:s3:::"
	arn         = prefix + destination
)

// TestLegacyReplicationDestination reads a replication policy that a Squid gateway stored.
func TestLegacyReplicationDestination(t *testing.T) {
	// Given a Squid cluster (setup.yaml) whose gateway stored a policy with the full ARN of
	// the destination, and a gateway of the image under test beside it. The latter returns a
	// policy that it stored itself as it was requested.
	lab := harness.Start(t)
	allowReplication(lab)
	createVersionedBuckets(lab, "tc-replication-legacy", "tc-replication-fresh", destination)
	putPolicy(lab, lab.S3, "tc-replication-legacy", arn)
	requireStored(lab, lab.Gateway, "tc-replication-legacy", arn)
	reader, client := startReader(lab)
	putPolicy(lab, client, "tc-replication-fresh", arn)
	requireStored(lab, reader, "tc-replication-fresh", formInRelease(lab, reader))
	requireDestination(t, getDestination(lab, client, "tc-replication-fresh"), arn)

	// When the gateway under test returns the policy of the Squid gateway.
	got := getDestination(lab, client, "tc-replication-legacy")
	requireStored(lab, lab.Gateway, "tc-replication-legacy", arn)

	// Then it is the ARN that was requested. The defect is reproduced if the gateway adds the
	// prefix once more.
	switch got {
	case prefix + arn:
		lab.Reproduced("doubled legacy destination ARN prefix")
	case arn:
		lab.NotReproduced()
	default:
		t.Fatalf("the destination of the legacy policy has neither one prefix nor two: %q", got)
	}
}
