package list_buckets_truncated

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// bucketNames returns n names in the order of a listing.
func bucketNames(n int) []string {
	var names []string
	for i := range n {
		names = append(names, fmt.Sprintf("tc-list-%02d", i))
	}
	return names
}

// listBuckets returns the names in the answer to one ListBuckets request.
func listBuckets(lab *harness.Lab) []string {
	lab.T.Helper()
	r := harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodGet, "/", nil, nil)
	harness.S3Require(lab.T, r, http.StatusOK)
	var list struct {
		Names []string `xml:"Buckets>Bucket>Name"`
	}
	if err := xml.Unmarshal(r.Body, &list); err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("ListBuckets: %v", list.Names)
	return list.Names
}

// listBucketsAsAdmin returns the sorted names of all buckets of the cluster.
func listBucketsAsAdmin(lab *harness.Lab) []string {
	lab.T.Helper()
	names := harness.Decode[[]string](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "list")))
	slices.Sort(names)
	return names
}

func requireList(t *testing.T, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("control not established: the list has the buckets %v, want %v", got, want)
	}
}
