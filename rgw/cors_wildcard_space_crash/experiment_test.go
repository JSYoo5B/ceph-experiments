package cors_wildcard_space_crash

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCORSWildcardSpace sends a cross-origin request to a bucket whose CORS rule has a star
// and a space as its origin.
func TestCORSWildcardSpace(t *testing.T) {
	// Given an object that everybody may read. A preflight request is allowed under a rule for
	// "http://*". Then "* " replaces this origin, and a request without an origin, which does
	// not use the rule, still succeeds.
	lab := harness.Start(t)
	createPublicObject(lab)
	allowOrigin(lab, "http://*")
	requireAllowed(t, sendPreflight(lab, "http://example.com"))
	allowOrigin(lab, "* ")
	requireSuccess(t, get(lab))

	// When the same preflight request arrives.
	answer := sendPreflight(lab, "http://example.com")

	// Then the gateway allows or refuses it and goes on. The defect is reproduced if the
	// gateway crashes. It reads the first element of an empty list, which is undefined, so the
	// signal can be a segmentation fault or an abort.
	after := readGateway(lab, answer)
	object := get(lab)
	answered := answer.Status == http.StatusOK || answer.Status == http.StatusForbidden
	switch {
	case answer.Lost && object.Lost && !after.Running && (after.endedBy("Segmentation fault") || after.endedBy("Aborted")):
		lab.Reproduced("the gateway crashed and the preflight request got no answer")
	case answered && object.Status == http.StatusOK && after.Running && after.Crash == "":
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway neither answered the preflight request nor crashed on it: %+v, %+v, GET %+v", answer, after, object)
	}
}
