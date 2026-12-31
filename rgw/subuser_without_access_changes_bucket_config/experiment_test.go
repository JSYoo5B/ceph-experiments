package subuser_without_access_changes_bucket_config

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type accessCase struct {
	client harness.S3Client
	bucket string
	// store is the answer to an upload of the client. It shows its access.
	store reply
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestBucketSettings changes settings of the buckets of a user, as the user and as subusers
// that may not write.
func TestBucketSettings(t *testing.T) {
	// The cases share the cluster and the user: each has buckets of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	user, reader, nobody := createUsers(lab)
	for name, c := range map[string]accessCase{
		"the user": {
			client: user, bucket: "tc-user", store: accepted,
			reproducesOnAffected: false,
		},
		"a subuser with read access": {
			client: reader, bucket: "tc-reader", store: denied,
			reproducesOnAffected: true,
		},
		"a subuser without access": {
			client: nobody, bucket: "tc-nobody", store: denied,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testSettings(lab.In(t), user, c) })
	}
}

func testSettings(lab *harness.Lab, user harness.S3Client, c accessCase) {
	// Given a bucket of the user and one with object lock, whose settings are those of the
	// user. The client may store an object or not.
	original := settings{Versioning: "Enabled", Origin: "https://parent.test", LockDays: 1}
	b := createBuckets(lab, user, c.bucket)
	requireReply(lab.T, storeObject(lab, c.client, b), c.store)
	requireReplies(lab.T, changeSettings(lab, user, b, original), allAccepted)
	requireSettings(lab.T, readSettings(lab, user, b), original)

	// When the client changes the versioning, the CORS rules and the object lock rule.
	changed := settings{Versioning: "Suspended", Origin: "https://subuser.test", LockDays: 2}
	replies := changeSettings(lab, c.client, b, changed)
	after := readSettings(lab, user, b)

	// Then the gateway denies all changes of a subuser that may not write. The defect is
	// reproduced if it takes them.
	lab.T.Logf("%+v", after)
	if !c.reproducesOnAffected {
		requireReplies(lab.T, replies, allAccepted)
		requireSettings(lab.T, after, changed)
		return
	}
	switch {
	case replies == allDenied && after == original:
		lab.NotReproduced()
	case replies == allAccepted && after == changed:
		lab.Reproduced("a subuser that may not write changed the versioning, the CORS rules and the object lock rule")
	default:
		lab.T.Fatalf("the changes were neither all made nor all denied: %+v, settings %+v", replies, after)
	}
}
