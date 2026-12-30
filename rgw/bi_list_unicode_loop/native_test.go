package bi_list_unicode_loop_test

import (
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	ascii, unicode = "tc-ascii", "tc-unicode"
	objects        = 1500
	// limit is far above the entries of one bucket, which has at most four for
	// each object.
	limit = 10 * 4 * objects
)

//go:embed list.py
var listProgram string

// TestListNonASCII reports whether the listing of a bucket index starts over
// without end if the names of the objects begin with a non-ASCII letter.
func TestListNonASCII(t *testing.T) {
	// Given two versioned buckets with one index shard and 1500 objects, whose
	// names begin with an ASCII letter in one and with "é" in the other.
	lab := harness.Start(t)
	// The buckets go with the cluster: a resharding that was stopped stands in the
	// way of a purge.
	fill(t, lab, ascii, "e")
	fill(t, lab, unicode, "é")
	control := observe(t, lab, ascii)

	// When radosgw-admin lists the index of the second one and reshards it.
	got := observe(t, lab, unicode)

	// Then an affected version prints the same entries again and again, and the
	// resharding does not end. A fixed one prints each entry once.
	lab.Report(judge(control, got))
}

// fill creates a versioned bucket with one index shard and stores the objects.
func fill(t *testing.T, lab *harness.Lab, bucket, prefix string) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket, nil, nil), http.StatusOK)
	harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "bucket", "reshard", "--bucket", bucket, "--num-shards", "1", "--yes-i-really-mean-it")
	enable := []byte("<VersioningConfiguration><Status>Enabled</Status></VersioningConfiguration>")
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"?versioning", enable, nil), http.StatusOK)
	for i := range objects {
		path := "/" + bucket + "/" + url.PathEscape(fmt.Sprintf("%s-%04d", prefix, i))
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, path, []byte("data"), nil), http.StatusOK)
	}
}

// observe lists the index of bucket and then reshards it to three shards, which
// gets two minutes.
func observe(t *testing.T, lab *harness.Lab, bucket string) result {
	t.Helper()
	r := result{Listing: harness.Decode[listing](t, lab.Python(listProgram, bucket, fmt.Sprint(limit)))}
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Gateway, "timeout", "120", "radosgw-admin", "bucket", "reshard", "--bucket", bucket, "--num-shards", "3", "--yes-i-really-mean-it")
	if err != nil {
		t.Fatal(err)
	}
	r.Reshard = code
	t.Logf("%s: %+v\n%s", bucket, r, out[max(0, len(out)-500):])
	return r
}
