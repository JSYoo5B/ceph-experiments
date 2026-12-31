package multipart_object_tags_unreadable

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type uploadCase struct {
	bucket string
	tag    string
	// multipart sends the object as a multipart upload with one part, and otherwise in a
	// single request.
	multipart bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestObjectTags uploads an object into a bucket whose policy depends on the tags of the
// object.
func TestObjectTags(t *testing.T) {
	// The cases share the cluster: each has a bucket and a user of its own, and none changes
	// the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]uploadCase{
		"no tag": {
			bucket: "tc-untagged", tag: "", multipart: false,
			reproducesOnAffected: false,
		},
		"a tag in a single request": {
			bucket: "tc-single", tag: "classification=secret", multipart: false,
			reproducesOnAffected: false,
		},
		"a tag in a multipart upload": {
			bucket: "tc-multipart", tag: "classification=secret", multipart: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUpload(lab.In(t), c) })
	}
}

func testUpload(lab *harness.Lab, c uploadCase) {
	// Given a bucket whose policy lets a user read all objects except those with the tag
	// classification=secret.
	lab.OwnBuckets(c.bucket)
	user := createUser(lab, c.bucket+"-reader")
	putPolicy(lab, c.bucket, `{"Version":"2012-10-17","Statement":[
		{"Effect":"Allow","Principal":{"AWS":"arn:aws:iam:::user/`+c.bucket+`-reader"},
		 "Action":"s3:GetObject","Resource":"arn:aws:s3:::`+c.bucket+`/*"},
		{"Effect":"Deny","Principal":{"AWS":"arn:aws:iam:::user/`+c.bucket+`-reader"},
		 "Action":"s3:GetObject","Resource":"arn:aws:s3:::`+c.bucket+`/*",
		 "Condition":{"StringEquals":{"s3:ExistingObjectTag/classification":"secret"}}}]}`)

	// When the owner uploads an object with the tag of the case.
	if c.multipart {
		uploadMultipart(lab, c.bucket, c.tag)
	} else {
		uploadSingle(lab, c.bucket, c.tag)
	}
	tags := readTags(lab, c.bucket)
	read := readObject(lab, user, c.bucket)

	// Then the owner gets the tag back, and the user cannot read the object if it is secret.
	// The defect is reproduced if the object is like one without tags.
	if !c.reproducesOnAffected {
		requireTags(lab.T, tags, c.tag)
		if c.tag == "" {
			requireAllowed(lab.T, read)
		} else {
			requireDenied(lab.T, read)
		}
		return
	}
	switch {
	case tags == "" && read == allowed:
		lab.Reproduced("the tags of a multipart upload cannot be read and the policy does not see them")
	case tags == c.tag && read == denied:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the object has the tags %q, and the user gets %+v", tags, read)
	}
}
