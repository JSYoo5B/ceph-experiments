package upload_part_copy_bad_source_abort

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestPartCopyPercentName copies a part of a multipart upload from an object with a percent
// sign in its name.
func TestPartCopyPercentName(t *testing.T) {
	// Given the objects "plain.txt" and "anyname%.txt", whose URL encoded name has %25. A
	// part copied from the first one completes an upload.
	lab := harness.Start(t)
	createBucket(lab)
	store(lab, "/plain.txt")
	store(lab, "/anyname%25.txt")
	requireCopied(t, copyAsOnlyPart(lab, "/plain.txt", "/control"))

	// When UploadPartCopy names the second one as the source.
	copied := copyAsOnlyPart(lab, "/anyname%25.txt", "/target")
	gateway := readGateway(lab, copied.Lost)
	source := get(lab, "/plain.txt")

	// Then the new object has the data of the source. The defect is reproduced if the
	// gateway aborts, because it decodes the name twice and gets an empty one.
	switch {
	case copied.Lost && gateway.abortedOnEmptyName() && source.Lost:
		lab.Reproduced("the gateway aborted on an empty object name and the request got no answer")
	case copied.hasData() && gateway.works() && source.hasData():
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway failed in another way: the copy %+v, %+v, the other object %+v", copied, gateway, source)
	}
}
