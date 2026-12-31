package multipart_object_lock_headers_dropped

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type holdCase struct {
	bucket string
	// multipart selects a multipart upload with one part instead of a plain PUT.
	multipart bool
	// headers belong to the PUT, or to the request that creates the multipart upload.
	headers http.Header
	// holdAfterwards sets the hold with a request of its own on the complete object.
	holdAfterwards bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestLegalHold deletes a version that was stored with a legal hold.
func TestLegalHold(t *testing.T) {
	// The cases share the cluster: each has a bucket of its own, and none changes the cluster.
	lab := harness.Start(t)
	legalHold := http.Header{"X-Amz-Object-Lock-Legal-Hold": {"ON"}}
	for name, c := range map[string]holdCase{
		"a plain PUT asks for the hold": {
			bucket: "/tc-plain", headers: legalHold,
			reproducesOnAffected: false,
		},
		"the hold is set after a multipart upload": {
			bucket: "/tc-held-later", multipart: true, holdAfterwards: true,
			reproducesOnAffected: false,
		},
		"the creation of a multipart upload asks for the hold": {
			bucket: "/tc-multipart", multipart: true, headers: legalHold,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testLegalHold(lab.In(t), c) })
	}
}

func testLegalHold(lab *harness.Lab, c holdCase) {
	// Given a bucket with object lock and without a default retention.
	createLockedBucket(lab, c.bucket)

	// When an object is stored with a legal hold, and its version is deleted.
	path := c.bucket + "/object"
	if c.multipart {
		harness.S3Multipart(lab.T, lab.Ctx, lab.S3, path, c.headers, []byte("part"))
	} else {
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte("plain"), c.headers), http.StatusOK)
	}
	if c.holdAfterwards {
		putLegalHold(lab, path)
	}
	got := deleteVersion(lab, path)

	// Then the version has the hold, and the gateway refuses to delete it. The defect is
	// reproduced if the version has no hold and is gone.
	if !c.reproducesOnAffected {
		requireHeld(lab.T, got)
		return
	}
	switch got {
	case deletedWithoutHold:
		lab.Reproduced("the completed object has no legal hold, and its version was deleted")
	case held:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the version is neither protected by its hold nor deleted without one: %+v", got)
	}
}
