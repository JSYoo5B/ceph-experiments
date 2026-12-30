package gap_list_reports_existing_objects_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-bucket/"
	pool   = "default.rgw.buckets.data"
)

// TestGapList reports whether rgw-gap-list reports an object that exists.
func TestGapList(t *testing.T) {
	// Given three objects that a client can read. One begins with an underscore.
	lab := harness.Start(t)
	lab.OwnBuckets("tc-bucket")
	for name, size := range map[string]int{underscore: 4, large: 8 << 20, small: 4} {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+name, make([]byte, size), nil), http.StatusOK)
		r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, bucket+name, nil, nil)
		harness.S3Require(t, r, http.StatusOK)
		if len(r.Body) != size {
			t.Fatalf("condition not established: %s has %d bytes, want %d", name, len(r.Body), size)
		}
	}

	// When the tool looks for lost objects, and again after one really is.
	o := observation{Before: gaps(t, lab)}
	removeTail(t, lab)
	o.After = gaps(t, lab)

	// Then an affected version reports the object with the underscore, and a fixed one only
	// the lost one.
	lab.Report(judge(o))
}

// gaps runs rgw-gap-list and returns which of the objects it reports.
func gaps(t *testing.T, lab *harness.Lab) report {
	t.Helper()
	list := lab.Exec("sh", "-c", "rm -rf /tmp/gaps && mkdir /tmp/gaps && cd /tmp/gaps && { rgw-gap-list -p "+pool+" >out 2>&1 || { cat out >&2; exit 1; }; } && cat gap-list-*.gap")
	t.Logf("gaps: %q", list)
	return report{
		Underscore: strings.Contains(list, underscore), Large: strings.Contains(list, large), Small: strings.Contains(list, small),
	}
}

// removeTail removes the only tail object in the pool.
func removeTail(t *testing.T, lab *harness.Lab) {
	t.Helper()
	var tails []string
	for _, name := range strings.Fields(lab.Exec("rados", "--pool", pool, "ls")) {
		if strings.Contains(name, "__shadow_") && !strings.Contains(strings.Join(tails, " "), name) {
			tails = append(tails, name)
		}
	}
	if len(tails) != 1 {
		t.Fatalf("condition not established: the tail objects: %q", tails)
	}
	lab.Exec("rados", "--pool", pool, "rm", tails[0], "--object-locator", tails[0])
}
