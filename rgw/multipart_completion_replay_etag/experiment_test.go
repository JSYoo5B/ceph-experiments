package multipart_completion_replay_etag

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRepeatedCompletion completes a multipart upload twice, like a client that has not got the
// first answer.
func TestRepeatedCompletion(t *testing.T) {
	// Given an upload whose only part is there, and the signed request that completes it. The
	// ETag of the object follows from the bytes.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	payload := []byte("multipart replay body")
	request := uploadPart(lab, payload)
	etag := etagOf(payload)

	// When the same request is sent twice. The first answer has the ETag, and the object has
	// the bytes and the ETag afterwards.
	first := complete(lab, request)
	second := complete(lab, request)
	requireETag(t, first, etag)
	requireStored(lab, payload, etag)

	// Then the second answer has the ETag in the same places as the first one: in its XML and,
	// if the first one has it there, in its header. The defect is reproduced if one of them is
	// empty.
	inHeader := first.headerIs(etag)
	headerLost := inHeader && second.headerIsEmpty()
	headerKept := !inHeader || second.headerIs(etag)
	switch {
	case second.xmlIsEmpty() && headerLost:
		lab.Reproduced("empty replay XML ETag, and missing or empty replay HTTP ETag")
	case second.xmlIsEmpty() && headerKept:
		lab.Reproduced("empty replay XML ETag")
	case second.XML == etag && headerLost:
		lab.Reproduced("missing or empty replay HTTP ETag")
	case second.XML == etag && headerKept:
		lab.NotReproduced()
	default:
		t.Fatalf("the second answer neither has the ETag %s nor lacks it: %+v, first %+v", etag, second, first)
	}
}
