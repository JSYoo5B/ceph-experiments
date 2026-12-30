package bi_list_ignores_max_entries_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// TestLimit reports whether radosgw-admin bi list prints more entries than its limit.
func TestLimit(t *testing.T) {
	// Given a bucket whose index has more entries than the limit.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	for i := range objects {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, fmt.Sprintf("/%s/object-%03d", bucket, i), nil, nil), http.StatusOK)
	}
	if n := list(t, lab); n != objects {
		t.Fatalf("control not established: %d entries without a limit, want %d", n, objects)
	}

	// When the command gets the limit.
	n := list(t, lab, "--max-entries", fmt.Sprint(limit))

	// Then an affected version prints all entries, and a fixed one as many as the limit.
	t.Logf("%d entries with a limit of %d", n, limit)
	lab.Report(judge(n))
}

// list returns the number of entries that radosgw-admin bi list prints.
func list(t *testing.T, lab *harness.Lab, args ...string) int {
	t.Helper()
	out := harness.RGWAdmin(t, lab.Ctx, lab.Gateway, append([]string{"bi", "list", "--bucket", bucket}, args...)...)
	return len(harness.Decode[[]json.RawMessage](t, string(out)))
}
