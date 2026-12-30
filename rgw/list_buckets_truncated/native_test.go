package list_buckets_truncated_test

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// chunk is rgw_list_buckets_max_chunk in setup.yaml.
const chunk = 5

// TestListBuckets reports whether ListBuckets returns only the first chunk of
// the buckets of a user.
func TestListBuckets(t *testing.T) {
	// Given a user whose four buckets fit in one chunk and are all listed.
	lab := harness.Start(t)
	var buckets []string
	for i := range 12 {
		buckets = append(buckets, fmt.Sprintf("tc-list-%02d", i))
	}
	lab.OwnBuckets(buckets[:chunk-1]...)
	if got := listBuckets(t, lab); !slices.Equal(got, buckets[:chunk-1]) {
		t.Fatalf("control not established: the list of %d buckets is %v", chunk-1, got)
	}

	// When the user has 12 buckets, which radosgw-admin lists.
	lab.OwnBuckets(buckets[chunk-1:]...)
	var stored []string
	if err := json.Unmarshal(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "list"), &stored); err != nil {
		t.Fatal(err)
	}
	if slices.Sort(stored); !slices.Equal(stored, buckets) {
		t.Fatalf("control not established: radosgw-admin lists %v", stored)
	}

	// Then an affected version lists the first five, and a fixed one all.
	lab.Report(judge(buckets, listBuckets(t, lab)))
}

// listBuckets returns the names in the answer to one ListBuckets request.
func listBuckets(t *testing.T, lab *harness.Lab) []string {
	t.Helper()
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodGet, "/", nil, nil)
	harness.S3Require(t, r, http.StatusOK)
	var list struct {
		Names []string `xml:"Buckets>Bucket>Name"`
	}
	if err := xml.Unmarshal(r.Body, &list); err != nil {
		t.Fatal(err)
	}
	t.Logf("ListBuckets: %v", list.Names)
	return list.Names
}
