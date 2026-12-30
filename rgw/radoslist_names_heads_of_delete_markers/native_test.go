package radoslist_names_heads_of_delete_markers_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const bucket = "tc-bucket"

// TestDeleteMarker reports whether bucket radoslist names an object for a delete marker.
func TestDeleteMarker(t *testing.T) {
	// Given a versioned bucket whose list names exactly its RADOS objects.
	lab := harness.Start(t)
	lab.OwnBuckets(bucket)
	harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/key", []byte("data"), nil), http.StatusOK)
	if d, _ := compare(t, lab, bucket); !d.none() {
		t.Fatalf("control not established: the bucket without a delete marker: %+v", d)
	}

	// When the key gets a delete marker.
	r := harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodDelete, "/"+bucket+"/key", nil, nil)
	harness.S3Require(t, r, http.StatusNoContent)
	if r.Headers.Get("X-Amz-Delete-Marker") != "true" {
		t.Fatal("condition not established: the delete has not added a delete marker")
	}
	version := r.Headers.Get("X-Amz-Version-Id")
	if version == "" {
		t.Fatal("condition not established: the delete marker has no version")
	}
	d, id := compare(t, lab, bucket)

	// Then the list of an affected version has a name that does not exist, and that of a
	// fixed one is still right.
	lab.Report(judge(d, id+"__:"+version+"_key"))
}

// compare compares the names that radosgw-admin bucket radoslist prints for a bucket with
// the RADOS objects of the bucket. It also returns the ID with which these names begin.
func compare(t *testing.T, lab *harness.Lab, bucket string) (difference, string) {
	t.Helper()
	listed := strings.Fields(string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "radoslist", "--bucket", bucket)))
	stats := harness.Decode[struct{ Marker string }](t, string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket)))
	var stored []string
	for _, line := range strings.Split(lab.Exec("rados", "--pool", "default.rgw.buckets.data", "ls"), "\n") {
		// rados prints the locator of an object after a tab.
		name, _, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(name, stats.Marker+"_") {
			stored = append(stored, name)
		}
	}
	d := diff(listed, stored)
	t.Logf("%s: listed %q, stored %q: %+v", bucket, listed, stored, d)
	return d, stats.Marker
}
