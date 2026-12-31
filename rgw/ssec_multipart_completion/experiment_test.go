package ssec_multipart_completion

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type completionCase struct {
	// uploadKey encrypts the upload. It is nil for an upload without encryption.
	uploadKey http.Header
	// sha256 declares a SHA-256 checksum for the upload.
	sha256 bool
	// completionKey is the key in the request that completes the upload, or nil.
	completionKey http.Header
	completes     bool
	// refusal is a part of the message of a refusal, if only one reason is right.
	refusal string
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestMultipartCompletion completes multipart uploads with and without the key that the
// customer has provided for them (SSE-C).
func TestMultipartCompletion(t *testing.T) {
	// The cases share the cluster and the bucket: each has an object of its own, and none
	// changes the cluster.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	key, otherKey := newCustomerKey(), newCustomerKey()
	for name, c := range map[string]completionCase{
		"no encryption": {
			uploadKey: nil, sha256: false, completionKey: nil,
			completes:            true,
			reproducesOnAffected: false,
		},
		"with the key": {
			uploadKey: key, sha256: false, completionKey: key,
			completes:            true,
			reproducesOnAffected: false,
		},
		"with another key": {
			uploadKey: key, sha256: false, completionKey: otherKey,
			completes: false, refusal: "MD5",
			reproducesOnAffected: false,
		},
		"with a checksum and without the key": {
			uploadKey: key, sha256: true, completionKey: nil,
			completes:            false,
			reproducesOnAffected: false,
		},
		"with a checksum and the key": {
			uploadKey: key, sha256: true, completionKey: key,
			completes:            true,
			reproducesOnAffected: false,
		},
		"without the key": {
			uploadKey: key, sha256: false, completionKey: nil,
			completes:            true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testCompletion(lab.In(t), c) })
	}
}

func testCompletion(lab *harness.Lab, c completionCase) {
	// Given a multipart upload with one part, which is encrypted with the key of the case.
	upload := startUpload(lab, c.uploadKey, c.sha256)
	uploadOnlyPart(lab, upload)
	requireChecksumKept(lab, upload)

	// When the upload is completed.
	got := complete(lab, upload, c.completionKey)
	if got.Completed {
		requireObject(lab, upload)
	} else {
		requireNoObject(lab, upload)
	}

	// Then the gateway needs the key only for an upload with a checksum. The defect is
	// reproduced if it refuses the upload without a checksum, because the request has no
	// encryption algorithm.
	if !c.reproducesOnAffected {
		if c.completes {
			requireCompleted(lab.T, got, upload)
		} else {
			requireRefused(lab.T, got, c.refusal)
		}
		return
	}
	switch {
	case got == algorithmMissing:
		lab.Reproduced("the completion of an upload without a checksum is refused, because the request has no customer key")
	case got.Completed:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the completion without the key is refused for another reason: %+v", got)
	}
}
