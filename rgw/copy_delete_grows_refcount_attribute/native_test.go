package copy_delete_grows_refcount_attribute_test

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-bucket/"
	pool   = "default.rgw.buckets.data"
)

// TestRetiredReferences reports whether the attribute with the references of a tail object
// grows with each copy that is deleted.
func TestRetiredReferences(t *testing.T) {
	// Given an object with one tail object, which has no references, and a small object,
	// which gets none from a copy.
	lab := harness.Start(t)
	lab.OwnBuckets("tc-bucket")
	upload(t, lab, "small", 4)
	head := objects(lab)
	upload(t, lab, "large", 8<<20)
	var tail []string
	for _, name := range objects(lab) {
		if strings.Contains(name, "__shadow_") {
			tail = append(tail, name)
		}
	}
	if len(head) != 1 || len(tail) != 1 {
		t.Fatalf("condition not established: the small object %q, the tail of the large one %q", head, tail)
	}
	if size := attribute(t, lab, tail[0]); size != 0 {
		t.Fatalf("control not established: %d bytes of references without a copy", size)
	}
	copyAndDelete(t, lab, "small", 1)
	if size := attribute(t, lab, head[0]); size != 0 {
		t.Fatalf("control not established: %d bytes of references at the small object", size)
	}
	copyAndDelete(t, lab, "large", 1)
	first := attribute(t, lab, tail[0])

	// When the large object is copied many times, and each copy is deleted.
	copyAndDelete(t, lab, "large", copies)
	last := attribute(t, lab, tail[0])

	// Then the attribute of an affected version has all the old references, and that of a
	// fixed one has kept its size.
	t.Logf("%d bytes of references after one copy, %d after %d more", first, last, copies)
	lab.Report(judge(last - first))
}

func upload(t *testing.T, lab *harness.Lab, key string, size int) {
	t.Helper()
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+key, make([]byte, size), nil), http.StatusOK)
}

// copyAndDelete copies an object and deletes the copy n times, and then collects the garbage.
func copyAndDelete(t *testing.T, lab *harness.Lab, key string, n int) {
	t.Helper()
	for range n {
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket+"copy", nil, http.Header{"X-Amz-Copy-Source": {bucket + key}}), http.StatusOK)
		harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodDelete, bucket+"copy", nil, nil), http.StatusNoContent)
	}
	last, err := harness.Poll(lab.Ctx, 3*time.Minute, time.Minute, time.Second, func(context.Context) (int, bool, error) {
		harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "gc", "process", "--include-all")
		left := harness.Decode[[]any](t, string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "gc", "list", "--include-all")))
		return len(left), len(left) == 0, nil
	})
	if err != nil {
		t.Fatalf("condition not established: %d entries left for the garbage collection: %v", last.Value, err)
	}
}

func objects(lab *harness.Lab) []string {
	return strings.Fields(lab.Exec("rados", "--pool", pool, "ls"))
}

// attribute returns the size of the attribute with the references, 0 if there is none.
func attribute(t *testing.T, lab *harness.Lab, object string) int {
	t.Helper()
	if !slices.Contains(strings.Fields(lab.Exec("rados", "--pool", pool, "listxattr", object)), "refcount") {
		return 0
	}
	size, err := strconv.Atoi(strings.TrimSpace(lab.Exec("bash", "-c", `set -o pipefail; rados --pool "$0" getxattr "$1" refcount | wc -c`, pool, object)))
	if err != nil {
		t.Fatal(err)
	}
	return size
}
