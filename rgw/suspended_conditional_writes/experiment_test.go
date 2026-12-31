package suspended_conditional_writes

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type conditionCase struct {
	bucket string
	// suspendVersioning gives the bucket versioning for the first version of the key and then
	// suspends it.
	suspendVersioning bool
	// send is the request with the condition.
	send sendFunc
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestConditionalWrites writes to a key with If-Match and If-None-Match.
func TestConditionalWrites(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and none changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]conditionCase{
		"PUT without versioning": {
			bucket: "/tc-put-plain", suspendVersioning: false, send: putObject,
			reproducesOnAffected: false,
		},
		"CompleteMultipartUpload without versioning": {
			bucket: "/tc-multipart-plain", suspendVersioning: false, send: completeMultipart,
			reproducesOnAffected: false,
		},
		"PUT with suspended versioning": {
			bucket: "/tc-put-suspended", suspendVersioning: true, send: putObject,
			reproducesOnAffected: true,
		},
		"CompleteMultipartUpload with suspended versioning": {
			bucket: "/tc-multipart-suspended", suspendVersioning: true, send: completeMultipart,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testConditionalWrites(lab.In(t), c) })
	}
}

func testConditionalWrites(lab *harness.Lab, c conditionCase) {
	// Given a key that exists. In the bucket with suspended versioning its only version is from
	// before the suspension. A key that never existed can be created once.
	lab.OwnBuckets(c.bucket)
	if c.suspendVersioning {
		harness.RGWSetVersioning(lab.T, lab.Ctx, lab.S3, c.bucket, "Enabled")
	}
	k := createKey(lab, c.bucket, "key", c.send)
	if c.suspendVersioning {
		harness.RGWSetVersioning(lab.T, lab.Ctx, lab.S3, c.bucket, "Suspended")
		k.requireOnlyFirstVersion()
	}
	requireCreatedOnce(lab, c.bucket+"/fresh", c.send)

	// When the key is written with conditions, before and after its deletion. The last argument
	// is the answer that S3 defines. An affected version cannot create the key again, so there
	// is nothing to replace.
	k.write("If-None-Match", "*", refused)
	k.write("If-Match", k.now.ETag, accepted)
	k.write("If-Match", wrongETag, refused)
	deleted := k.now.ETag
	k.delete(c.suspendVersioning)
	k.write("If-Match", deleted, noSuchKey)
	k.write("If-None-Match", "*", accepted)
	if k.now.exists() {
		k.write("If-None-Match", "*", refused)
		k.write("If-Match", k.now.ETag, accepted)
	}

	// Then every write has this answer. The defect is reproduced if the gateway refuses writes
	// whose condition holds, and also answers 412 instead of 404 for the deleted key.
	requireNoPendingUploads(lab, c.bucket)
	if c.suspendVersioning {
		k.requireFirstVersionKept()
	}
	wrong := k.wrongAnswers()
	if !c.reproducesOnAffected {
		requireNone(lab.T, wrong)
		return
	}
	switch {
	case len(wrong) > 0 && allRefused(wrong):
		lab.Reproduced("conditional writes get 412 instead of a success or 404")
	case len(wrong) == 0:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("conditional writes have other wrong answers than 412: %+v", wrong)
	}
}
