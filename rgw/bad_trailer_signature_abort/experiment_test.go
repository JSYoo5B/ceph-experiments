package bad_trailer_signature_abort

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestTrailerSignature uploads an object in signed chunks with a wrong signature of the
// trailer.
func TestTrailerSignature(t *testing.T) {
	// Given a gateway that stores such an upload if all signatures are correct.
	lab := harness.Start(t)
	createBucket(lab)
	stored := reply{Status: http.StatusOK, Body: payload}
	requireStatus(t, upload(lab, "/correct", correctTrailer), http.StatusOK)
	requireReply(t, get(lab, "/correct"), stored)

	// When only the signature of the trailer is wrong.
	answer := upload(lab, "/wrong", wrongTrailer)

	// Then the gateway refuses the upload and goes on. The defect is reproduced if it aborts,
	// because nothing catches the exception for the wrong signature.
	after := readGateway(lab, answer)
	object := get(lab, "/correct")
	refused := reply{Status: http.StatusForbidden, Code: "SignatureDoesNotMatch"}
	switch {
	case answer.Lost && object.Lost && !after.Running && after.aborted() && after.Cause == signatureError:
		lab.Reproduced("the gateway aborted on the wrong signature and the upload got no answer")
	case answer == refused && object == stored && after.Running && after.Crash == "":
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway neither refused the upload nor aborted on it: %+v, %+v, GET of the first object %+v", answer, after, object)
	}
}
