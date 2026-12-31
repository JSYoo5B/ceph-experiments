package copy_delete_grows_refcount_attribute

import (
	"context"
	_ "embed"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "tc-bucket"
	pool   = "default.rgw.buckets.data"
)

// attributeSizeProgram reads the attribute with librados, because the command rados getxattr
// prints this attribute as text from Reef on.
//
//go:embed print_attribute_size.py
var attributeSizeProgram string

func upload(lab *harness.Lab, key string, size int) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/"+key, make([]byte, size), nil), http.StatusOK)
}

// copyAndDelete copies an object and deletes the copy n times, and then collects the garbage.
func copyAndDelete(lab *harness.Lab, key string, n int) {
	lab.T.Helper()
	for range n {
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, "/"+bucket+"/copy", nil, http.Header{"X-Amz-Copy-Source": {"/" + bucket + "/" + key}}), http.StatusOK)
		harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodDelete, "/"+bucket+"/copy", nil, nil), http.StatusNoContent)
	}
	collectGarbage(lab)
}

// collectGarbage runs the garbage collection until nothing is left for it.
func collectGarbage(lab *harness.Lab) {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, 3*time.Minute)
	defer cancel()
	for left := []any{nil}; len(left) > 0; time.Sleep(time.Second) {
		_, err := lab.Gateway.Admin(ctx, "gc", "process", "--include-all")
		if err != nil {
			lab.T.Fatalf("condition not established: %d entries left for the garbage collection: %v", len(left), err)
		}
		out, err := lab.Gateway.Admin(ctx, "gc", "list", "--include-all")
		if err != nil {
			lab.T.Fatalf("condition not established: the list of the garbage collection: %v", err)
		}
		left = harness.Decode[[]any](lab.T, string(out))
	}
}

// onlyObject returns the only RADOS object whose name contains part.
func onlyObject(lab *harness.Lab, part string) string {
	lab.T.Helper()
	var found []string
	for _, name := range strings.Fields(lab.Exec("rados", "--pool", pool, "ls")) {
		if strings.Contains(name, part) {
			found = append(found, name)
		}
	}
	if len(found) != 1 {
		lab.T.Fatalf("condition not established: got the RADOS objects %q with %q in the name, want one", found, part)
	}
	return found[0]
}

// noAttribute is the size of an attribute that does not exist.
const noAttribute = -1

// attributeSize returns the size of the attribute with the references as the OSD stores it.
func attributeSize(lab *harness.Lab, object string) int {
	lab.T.Helper()
	size, err := strconv.Atoi(strings.TrimSpace(lab.Python(attributeSizeProgram, pool, object)))
	if err != nil {
		lab.T.Fatal(err)
	}
	return size
}

func requireNoReferences(t *testing.T, size int) {
	t.Helper()
	if size != noAttribute {
		t.Fatalf("control not established: %d bytes of references at an object that no copy shares", size)
	}
}

// requireReferences requires the attribute. All versions keep a reference for the object
// itself, so without the attribute no copy has shared the tail object.
func requireReferences(t *testing.T, size int) {
	t.Helper()
	if size <= 0 {
		t.Fatal("condition not established: the copy has not shared the tail object")
	}
}
