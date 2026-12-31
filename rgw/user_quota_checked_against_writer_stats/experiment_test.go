package user_quota_checked_against_writer_stats

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// quota is the number of objects that the owner of the bucket may have.
const quota = 4

type writerCase struct {
	bucket string
	owner  string
	writer string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestUploadAboveQuota stores objects in a bucket whose owner has used up the user quota.
func TestUploadAboveQuota(t *testing.T) {
	// The cases share the cluster: each has a bucket and users of its own, and none changes
	// the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]writerCase{
		"the owner of the bucket": {
			bucket: "tc-own", owner: "tc-owner-1", writer: "tc-owner-1",
			reproducesOnAffected: false,
		},
		"another user": {
			bucket: "tc-shared", owner: "tc-owner-2", writer: "tc-writer-2",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUploadAboveQuota(lab.In(t), c) })
	}
}

func testUploadAboveQuota(lab *harness.Lab, c writerCase) {
	// Given a user with a quota of four objects who has used it up in one bucket, so that
	// a fifth one is refused. The policy of the bucket lets the writer store objects.
	owner := createUser(lab, c.owner)
	writer := owner
	if c.writer != c.owner {
		writer = createUser(lab, c.writer)
	}
	setUserQuota(lab, c.owner, quota)
	createBucket(lab, owner, c.bucket, c.writer)
	for range quota {
		requireStored(lab.T, upload(lab, owner, c.bucket))
	}
	requireQuotaInForce(lab.T, upload(lab, owner, c.bucket))

	// When the writer uploads three objects.
	answers := [3]reply{}
	for i := range answers {
		answers[i] = upload(lab, writer, c.bucket)
	}
	objects := countObjects(lab, owner, c.bucket)

	// Then the quota of the owner refuses them. The defect is reproduced if all are stored,
	// because the gateway compares the quota with what the writer has.
	if !c.reproducesOnAffected {
		requireRefused(lab.T, answers, objects)
		return
	}
	switch {
	case answers == [3]reply{stored, stored, stored} && objects == quota+3:
		lab.Reproduced("another user stored 3 objects above the user quota of the bucket owner")
	case answers == [3]reply{refused, refused, refused} && objects == quota:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the uploads were neither all stored nor all refused for the quota: %+v, %d objects", answers, objects)
	}
}
