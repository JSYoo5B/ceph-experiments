package website_root_without_bucket_crash

import (
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestWebsiteRootWithoutBucket asks the website endpoint for its root, without the name of a
// bucket.
func TestWebsiteRootWithoutBucket(t *testing.T) {
	// Given a gateway whose website name is website.test (setup.yaml). It serves the index
	// document of a bucket and answers 404 for a bucket that does not exist.
	lab := harness.Start(t)
	createWebsite(lab, "tc-site")
	requireServed(t, get(lab, "tc-site.website.test"))
	requireStatus(t, get(lab, "tc-missing.website.test"), http.StatusNotFound)

	// When an anonymous request has the website name without a bucket as its host.
	root := get(lab, "website.test")
	g := readGateway(lab, root)
	index := get(lab, "tc-site.website.test")

	// Then the gateway answers with a client error and still serves the bucket. The defect is
	// reproduced if it crashes instead.
	switch {
	case root.Lost && g.segfaulted() && index.Lost:
		lab.Reproduced("the gateway crashed with a segmentation fault and the request got no answer")
	case root.clientError() && g == running && index == served:
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway neither crashed nor answered with a client error and went on: %+v, %+v, index %+v", root, g, index)
	}
}
