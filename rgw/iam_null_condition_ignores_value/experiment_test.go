package iam_null_condition_ignores_value

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type conditionCase struct {
	// null is the value of the condition Null for the key s3:x-amz-grant-read. "true" is
	// about requests without the key, and "false" about those with it.
	null string
	// want are the right answers to an upload with the key and to one without it.
	want answers
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestNullCondition uploads to a bucket whose policy denies some uploads with a Null
// condition.
func TestNullCondition(t *testing.T) {
	// The cases share the cluster: each has a bucket and a user of its own.
	lab := harness.Start(t)
	for name, c := range map[string]conditionCase{
		"the policy denies uploads without the key": {
			null: "true", want: answers{With: allowed, Without: denied},
			reproducesOnAffected: false,
		},
		"the policy denies uploads with the key": {
			null: "false", want: answers{With: denied, Without: allowed},
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testNullCondition(lab.In(t), c) })
	}
}

func testNullCondition(lab *harness.Lab, c conditionCase) {
	// Given a bucket whose policy lets a user upload, and denies it again on the condition.
	bucket, user := "tc-null-"+c.null, "tc-writer-"+c.null
	lab.OwnBuckets(bucket)
	writer := createUser(lab, user)
	putPolicy(lab, bucket, `{"Version":"2012-10-17","Statement":[
		{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam:::user/`+user+`"},"Action":"s3:PutObject","Resource":"arn:aws:s3:::`+bucket+`/*"},
		{"Effect":"Deny","Principal":{"AWS":"arn:aws:iam:::user/`+user+`"},"Action":"s3:PutObject","Resource":"arn:aws:s3:::`+bucket+`/*",
		 "Condition":{"Null":{"s3:x-amz-grant-read":"`+c.null+`"}}}]}`)

	// When the user uploads an object with the header x-amz-grant-read, which sets the key,
	// and one without it.
	got := answers{
		With:    upload(lab, writer, "/"+bucket+"/with", "id="+user),
		Without: upload(lab, writer, "/"+bucket+"/without", ""),
	}

	// Then the policy denies one of them. The defect is reproduced if it denies the wrong
	// one, because "false" has the effect of "true".
	if !c.reproducesOnAffected {
		requireAnswers(lab.T, got, c.want)
		return
	}
	switch got {
	case answers{With: allowed, Without: denied}:
		lab.Reproduced("a Null condition with the value false has the effect of true")
	case c.want:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the policy denies neither exactly the upload with the key nor exactly the one without it: %+v", got)
	}
}
