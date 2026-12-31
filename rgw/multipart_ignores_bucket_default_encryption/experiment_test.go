package multipart_ignores_bucket_default_encryption

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type uploadCase struct {
	bucket string
	upload func(lab *harness.Lab, path, data string)
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestDefaultEncryption uploads an object to a bucket whose default is encryption.
func TestDefaultEncryption(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and none changes the
	// gateway.
	lab := harness.Start(t)
	for name, c := range map[string]uploadCase{
		"in one request": {
			bucket: "tc-single", upload: putObject,
			reproducesOnAffected: false,
		},
		"as a multipart upload": {
			bucket: "tc-multipart", upload: putMultipart,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUpload(lab.In(t), c) })
	}
}

func testUpload(lab *harness.Lab, c uploadCase) {
	// Given a bucket with SSE-KMS as its default encryption. An object from before is still
	// plain text, which shows that the test finds plain text in the data pool. One of a single
	// request is encrypted, which shows that the default is in effect in this bucket.
	lab.OwnBuckets(c.bucket)
	before, after, object := "/"+c.bucket+"/before", "/"+c.bucket+"/after", "/"+c.bucket+"/object"
	putObject(lab, before, textOf(before))
	putDefaultEncryption(lab, c.bucket, "aws:kms", kmsKey)
	putObject(lab, after, textOf(after))
	requirePlainText(lab.T, readStorage(lab, before))
	requireEncrypted(lab.T, readStorage(lab, after))

	// When an object is uploaded without encryption headers.
	c.upload(lab, object, textOf(object))

	// Then it is encrypted with the key of the bucket. The defect is reproduced if it is
	// stored as plain text, and the gateway also reports no encryption.
	got := readStorage(lab, object)
	if !c.reproducesOnAffected {
		requireEncrypted(lab.T, got)
		return
	}
	switch got {
	case plainText:
		lab.Reproduced("the object of a multipart upload is stored as plain text")
	case encrypted:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the object is neither plain text nor encrypted: %+v", got)
	}
}
