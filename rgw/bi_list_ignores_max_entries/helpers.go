package bi_list_ignores_max_entries

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

func putObjects(lab *harness.Lab, count int) {
	lab.T.Helper()
	for i := range count {
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, fmt.Sprintf("/%s/object-%03d", bucket, i), nil, nil), http.StatusOK)
	}
}

// listIndex returns the number of entries that radosgw-admin bi list prints.
func listIndex(lab *harness.Lab, args ...string) int {
	lab.T.Helper()
	out := harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, append([]string{"bi", "list", "--bucket", bucket}, args...)...)
	entries := len(harness.Decode[[]json.RawMessage](lab.T, string(out)))
	lab.T.Logf("bi list %q: %d entries", args, entries)
	return entries
}

func requireEntries(t *testing.T, got, want int) {
	t.Helper()
	if got != want {
		t.Fatalf("control not established: bi list prints %d entries without a limit, want %d", got, want)
	}
}
