package gap_list_reports_existing_objects

import (
	"net/http"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-bucket"
	pool   = "default.rgw.buckets.data"
)

// store stores an object of this size and requires that a client can read it.
func store(lab *harness.Lab, name string, size int) {
	lab.T.Helper()
	path := "/" + bucket + "/" + name
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, make([]byte, size), nil), http.StatusOK)
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, path, nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	if len(r.Body) != size {
		lab.T.Fatalf("condition not established: %s has %d bytes, want %d", name, len(r.Body), size)
	}
}

// listGaps runs rgw-gap-list for the data pool and returns which of the objects it reports
// as lost.
func listGaps(lab *harness.Lab, names ...string) []string {
	lab.T.Helper()
	// The tool writes its report into the current directory.
	list := lab.Exec("sh", "-c", "rm -rf /tmp/gaps && mkdir /tmp/gaps && cd /tmp/gaps && { rgw-gap-list -p "+pool+" >out 2>&1 || { cat out >&2; exit 1; }; } && cat gap-list-*.gap")
	lab.T.Logf("gaps: %q", list)
	var reported []string
	for _, name := range names {
		if strings.Contains(list, name) {
			reported = append(reported, name)
		}
	}
	return reported
}

// removeOnlyTail removes the tail object in the pool, of which there must be one. "rados ls"
// can print its locator after the name, which is not another object.
func removeOnlyTail(lab *harness.Lab) {
	lab.T.Helper()
	var tails []string
	for _, name := range strings.Fields(lab.Exec("rados", "--pool", pool, "ls")) {
		if strings.Contains(name, "__shadow_") && !strings.Contains(strings.Join(tails, " "), name) {
			tails = append(tails, name)
		}
	}
	if len(tails) != 1 {
		lab.T.Fatalf("condition not established: the tail objects: %q", tails)
	}
	lab.Exec("rados", "--pool", pool, "rm", tails[0], "--object-locator", tails[0])
}
