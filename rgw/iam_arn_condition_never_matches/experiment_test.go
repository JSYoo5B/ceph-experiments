package iam_arn_condition_never_matches

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	keyOne = "arn:aws:kms:us-east-1:111122223333:key/one"
	keyTwo = "arn:aws:kms:us-east-1:111122223333:key/two"
)

type conditionCase struct {
	bucket string
	// operator compares the KMS key of an upload with keyOne.
	operator string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestDenyOtherKeys uploads objects to a bucket whose policy denies every KMS key but one.
func TestDenyOtherKeys(t *testing.T) {
	// The cases share the cluster: each has a bucket with a policy of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]conditionCase{
		"the policy compares strings": {
			bucket: "tc-string-condition", operator: "StringNotEquals",
			reproducesOnAffected: false,
		},
		"the policy compares ARNs": {
			bucket: "tc-arn-condition", operator: "ArnNotEquals",
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testDenyOtherKeys(lab.In(t), c) })
	}
}

func testDenyOtherKeys(lab *harness.Lab, c conditionCase) {
	// Given a bucket that takes objects with either key, and then a policy that denies an
	// upload if its key is not equal to the first one.
	lab.OwnBuckets(c.bucket)
	requireStored(lab.T, upload(lab, c.bucket, "without-policy", keyTwo))
	denyUploads(lab, c.bucket, c.operator, "s3:x-amz-server-side-encryption-aws-kms-key-id", keyOne)

	// When an object is uploaded with each key.
	one := upload(lab, c.bucket, "one", keyOne)
	two := upload(lab, c.bucket, "two", keyTwo)
	object := head(lab, c.bucket, "two")

	// Then only the one with the first key is stored. The defect is reproduced if the other
	// one is stored too, because the condition never matches.
	requireStored(lab.T, one)
	if !c.reproducesOnAffected {
		requireDenied(lab.T, two, object)
		return
	}
	switch {
	case two == stored && object == objectWith(keyTwo):
		lab.Reproduced("an upload that ArnNotEquals denies was stored")
	case two == denied && object == noObject:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the upload was neither stored nor denied: %+v, HEAD %+v", two, object)
	}
}
