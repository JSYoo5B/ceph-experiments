package radoslist_wrong_name_for_underscore_key

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

func upload(lab *harness.Lab, bucket, key string) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, []byte("data"), nil), http.StatusOK)
}

// bucketID returns the ID with which the names of the RADOS objects of a bucket begin.
func bucketID(lab *harness.Lab, bucket string) string {
	lab.T.Helper()
	return harness.Decode[struct{ Marker string }](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "stats", "--bucket", bucket))).Marker
}

// listedObjects returns the names that radosgw-admin bucket radoslist prints.
func listedObjects(lab *harness.Lab, bucket string) []string {
	lab.T.Helper()
	return strings.Fields(string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "bucket", "radoslist", "--bucket", bucket)))
}

// storedObjects returns the RADOS objects of the bucket with this ID.
func storedObjects(lab *harness.Lab, id string) []string {
	lab.T.Helper()
	return namesWithPrefix(lab.Exec("rados", "--pool", "default.rgw.buckets.data", "ls"), id+"_")
}

// namesWithPrefix reads the output of rados ls, which prints the locator of an object after
// a tab.
func namesWithPrefix(output, prefix string) []string {
	var names []string
	for _, line := range strings.Split(output, "\n") {
		name, _, _ := strings.Cut(line, "\t")
		if strings.HasPrefix(name, prefix) {
			names = append(names, name)
		}
	}
	return names
}

// missingIn returns the names that the list does not have.
func missingIn(list, names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(name string) bool { return slices.Contains(list, name) })
}

func requireNone(t *testing.T, onlyStored, onlyListed []string) {
	t.Helper()
	if len(onlyStored)+len(onlyListed) != 0 {
		t.Fatalf("control not established: %q are not in the list, and %q do not exist", onlyStored, onlyListed)
	}
}
