package radoslist_wrong_name_for_underscore_key_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestUnderscore reports whether bucket radoslist names the head object of a versioned key
// that begins with an underscore.
func TestUnderscore(t *testing.T) {
	// Given buckets whose list names exactly their RADOS objects.
	lab := harness.Start(t)
	upload(t, lab, "tc-normal", "key", true)
	upload(t, lab, "tc-plain", "_key", false)
	for _, bucket := range []string{"tc-normal", "tc-plain"} {
		if d, _ := compare(t, lab, bucket); !d.none() {
			t.Fatalf("control not established: %s: %+v", bucket, d)
		}
	}

	// When a versioned key begins with an underscore.
	upload(t, lab, "tc-versioned", "_key", true)
	d, id := compare(t, lab, "tc-versioned")

	// Then the list of an affected version does not have the head object, and that of a
	// fixed one is complete.
	lab.Report(judge(d, id))
}

func upload(t *testing.T, lab *harness.Lab, bucket, key string, versioned bool) {
	t.Helper()
	lab.OwnBuckets(bucket)
	if versioned {
		harness.RGWSetVersioning(t, lab.Ctx, lab.S3, bucket, "Enabled")
	}
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte("data"), nil), http.StatusOK)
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
