package gc_shard_stops_on_deleted_pool

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket = "/tc-gc"
	// The data pools of the storage classes STANDARD and DOOMED.
	standardPool, doomedPool = "default.rgw.buckets.data", "tc-gc.doomed.data"
)

// createBucket creates the bucket, which goes with the cluster.
func createBucket(lab *harness.Lab) {
	lab.T.Helper()
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
}

// storeAndDelete stores an object of 12 MiB in the storage class and deletes it. Its data
// must stay in the pool until garbage collection.
func storeAndDelete(lab *harness.Lab, class, pool string) {
	lab.T.Helper()
	path := bucket + "/" + strings.ToLower(class)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodPut, path, bytes.Repeat([]byte("x"), 12<<20), http.Header{"X-Amz-Storage-Class": {class}}), http.StatusOK)
	harness.S3Require(lab.T, harness.S3Do(lab.T, lab.Ctx, lab.S3, "s3", http.MethodDelete, path, nil, nil), http.StatusNoContent)
	if countObjects(lab, pool) == 0 {
		lab.T.Fatalf("condition not established: the deleted object left no data in %s", pool)
	}
}

// collectGarbage runs one pass of garbage collection. The command also succeeds when it
// stops at the missing pool.
func collectGarbage(lab *harness.Lab) {
	lab.T.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Gateway, "radosgw-admin", "gc", "process", "--include-all")
	if err != nil {
		lab.T.Fatal(err)
	}
	lab.T.Logf("gc process: exit code %d %s", code, out)
	if code != 0 {
		lab.T.Fatalf("garbage collection failed with the exit code %d", code)
	}
}

// queue has the number of entries of garbage collection, and of RADOS objects in the pool of
// STANDARD, which is not deleted.
type queue struct{ Entries, Objects int }

func readQueue(lab *harness.Lab) queue {
	lab.T.Helper()
	entries := harness.Decode[[]struct{}](lab.T, string(harness.RGWAdmin(lab.T, lab.Ctx, lab.Gateway, "gc", "list", "--include-all")))
	q := queue{Entries: len(entries), Objects: countObjects(lab, standardPool)}
	lab.T.Logf("%+v", q)
	return q
}

func countObjects(lab *harness.Lab, pool string) int {
	lab.T.Helper()
	return len(strings.Fields(lab.Exec("rados", "--pool", pool, "ls")))
}

// requireTwoEntries requires that garbage collection has no other work than one object of
// each pool.
func requireTwoEntries(t *testing.T, q queue) {
	t.Helper()
	if q.Entries != 2 || q.Objects == 0 {
		t.Fatalf("condition not established: garbage collection has other work than one object of each pool: %+v", q)
	}
}

func requireEmpty(t *testing.T, q queue) {
	t.Helper()
	if q != (queue{}) {
		t.Fatalf("control not established: garbage collection with both pools left %+v", q)
	}
}

func requireNoObjects(lab *harness.Lab, pool string) {
	lab.T.Helper()
	if n := countObjects(lab, pool); n > 0 {
		lab.T.Fatalf("control not established: garbage collection left %d objects in %s", n, pool)
	}
}
