package copy_source_preconditions_ignored

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestCopySourcePreconditions copies an object under conditions on its ETag that do not hold.
func TestCopySourcePreconditions(t *testing.T) {
	// Given a source object. A copy that requires its ETag replaces another object.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	etag := store(lab, "source", sourceData)
	requireReplaced(t, copyOver(lab, "control", "X-Amz-Copy-Source-If-Match", etag))

	// When it is copied over another object if its ETag is one that it does not have, and if
	// its ETag is not the one that it has.
	match := copyOver(lab, "if-match", "X-Amz-Copy-Source-If-Match", `"00000000000000000000000000000000"`)
	noneMatch := copyOver(lab, "if-none-match", "X-Amz-Copy-Source-If-None-Match", etag)

	// Then both copies are refused and leave the destinations. RGW answers the second one
	// with 304 instead of 412. The defect is reproduced if both destinations are replaced.
	switch {
	case match == replaced && noneMatch == replaced:
		lab.Reproduced("the copies with another ETag in If-Match and with the current ETag in If-None-Match replaced the destination")
	case match == preconditionFailed && (noneMatch == preconditionFailed || noneMatch.notModified()):
		lab.NotReproduced()
	default:
		t.Fatalf("the copies were neither both made nor both refused: %+v, %+v", match, noneMatch)
	}
}
