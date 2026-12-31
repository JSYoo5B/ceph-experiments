package radoslist_names_heads_of_delete_markers

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// difference has the names that are only in the list or only in the pool.
type difference struct {
	OnlyListed, OnlyStored []string
}

func (d difference) none() bool {
	return len(d.OnlyListed)+len(d.OnlyStored) == 0
}

// diff compares the names in the list with those in the pool.
func diff(listed, stored []string) difference {
	var d difference
	for _, name := range listed {
		if !slices.Contains(stored, name) {
			d.OnlyListed = append(d.OnlyListed, name)
		}
	}
	for _, name := range stored {
		if !slices.Contains(listed, name) {
			d.OnlyStored = append(d.OnlyStored, name)
		}
	}
	return d
}

// compareListWithPool compares the names that radosgw-admin bucket radoslist prints for the
// bucket with the RADOS objects of the bucket.
func compareListWithPool(lab *harness.Lab) difference {
	lab.T.Helper()
	listed := strings.Fields(string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "radoslist", "--bucket", bucket)))
	id := idOfBucket(lab)
	var stored []string
	for _, line := range strings.Split(lab.Exec("rados", "--pool", "default.rgw.buckets.data", "ls"), "\n") {
		// rados prints the locator of an object after a tab.
		name, _, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(name, id+"_") {
			stored = append(stored, name)
		}
	}
	d := diff(listed, stored)
	lab.T.Logf("listed %q, stored %q: %+v", listed, stored, d)
	return d
}

// idOfBucket returns the ID with which the names of the RADOS objects of the bucket begin.
func idOfBucket(lab *harness.Lab) string {
	lab.T.Helper()
	return harness.Decode[struct{ Marker string }](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket))).Marker
}

func requireSame(t *testing.T, d difference) {
	t.Helper()
	if !d.none() {
		t.Fatalf("control not established: the list and the pool differ without a delete marker: %+v", d)
	}
}

// requireDeleteMarker requires that a DELETE has added a delete marker and returns its
// version.
func requireDeleteMarker(t *testing.T, deleted harness.S3Response) string {
	t.Helper()
	version := deleted.Headers.Get("X-Amz-Version-Id")
	if deleted.Code != http.StatusNoContent || deleted.Headers.Get("X-Amz-Delete-Marker") != "true" || version == "" {
		t.Fatalf("condition not established: the delete has the status %d and no delete marker with a version", deleted.Code)
	}
	return version
}
