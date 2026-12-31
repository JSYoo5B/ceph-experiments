package policy_wildcard_no_backtracking

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type uploadCase struct {
	bucket, key string
	// denied tells whether the key matches the pattern *.js of the policy.
	denied bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestPolicyWildcard uploads an object into a bucket whose policy denies all keys that match
// a pattern with a star.
func TestPolicyWildcard(t *testing.T) {
	// The cases share the cluster: each has a bucket with a policy of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]uploadCase{
		"the key does not match": {
			bucket: "tc-wildcard-none", key: "test.txt", denied: false,
			reproducesOnAffected: false,
		},
		"the key matches and has one dot": {
			bucket: "tc-wildcard-one", key: "test.js", denied: true,
			reproducesOnAffected: false,
		},
		"the key matches and has another dot before the suffix": {
			bucket: "tc-wildcard-two", key: "test.1.js", denied: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUpload(lab.In(t), c) })
	}
}

func testUpload(lab *harness.Lab, c uploadCase) {
	// Given a bucket whose policy denies uploads of *.js to everybody.
	lab.OwnBuckets(c.bucket)
	putPolicy(lab, c.bucket, `{"Version":"2012-10-17","Statement":[{
		"Effect":"Deny","Principal":"*","Action":"s3:PutObject","Resource":"arn:aws:s3:::`+c.bucket+`/*.js"}]}`)

	// When the owner of the bucket uploads an object.
	got := upload(lab, c.bucket, c.key)

	// Then the gateway refuses a key that matches. The defect is reproduced if it stores the
	// object.
	if !c.reproducesOnAffected {
		if c.denied {
			requireRefused(lab.T, got)
		} else {
			requireStored(lab.T, got)
		}
		return
	}
	switch got {
	case stored:
		lab.Reproduced("an object was stored under a key that the policy denies")
	case refused:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the object was neither stored nor refused: %+v", got)
	}
}
