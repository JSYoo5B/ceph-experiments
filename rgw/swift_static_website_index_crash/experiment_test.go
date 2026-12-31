package swift_static_website_index_crash

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestSwiftWebsiteIndex sends an anonymous request for a container with an index page.
func TestSwiftWebsiteIndex(t *testing.T) {
	// Given a container that everybody may read, with the page index.html in it. The page is
	// served under its name, and the container gets an answer without an index setting. Then
	// the page becomes the index of the container.
	lab := harness.Start(t)
	owner := login(lab)
	owner.store(http.MethodPut, "/tc-site", "", http.Header{"X-Container-Read": {".r:*"}})
	owner.store(http.MethodPut, "/tc-site/index.html", page, nil)
	requireServed(t, get(lab, "/tc-site/index.html"))
	requireAnswered(t, get(lab, "/tc-site/"))
	owner.store(http.MethodPost, "/tc-site", "", http.Header{"X-Container-Meta-Web-Index": {"index.html"}})

	// When an anonymous request asks for the container.
	answer := get(lab, "/tc-site/")

	// Then the gateway serves the page and goes on. The defect is reproduced if it crashes,
	// because it looks for the page without a bucket.
	after := readGateway(lab, answer)
	object := get(lab, "/tc-site/index.html")
	switch {
	case answer.Lost && object.Lost && !after.Running && after.endedBy("Segmentation fault"):
		lab.Reproduced("the gateway crashed with a segmentation fault and the request got no answer")
	case answer == served && object == served && after.Running && after.Crash == "":
		lab.NotReproduced()
	default:
		t.Fatalf("the container neither crashed the gateway nor served the page: %+v, %+v, GET of the page %+v", answer, after, object)
	}
}
