package gc_shard_stops_on_deleted_pool_test

import (
	"bytes"
	"net/http"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	bucket               = "/tc-gc"
	defaultPool, doomed  = "default.rgw.buckets.data", "tc-gc.doomed.data"
	standard, doomedType = "STANDARD", "DOOMED"
)

// TestGCAfterPoolDeletion reports whether garbage collection stops at the data of
// a pool that was deleted and never removes later objects of another pool.
func TestGCAfterPoolDeletion(t *testing.T) {
	// Given a gateway with two data pools, whose deleted objects garbage
	// collection removes from both.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mon", "mon_allow_pool_delete", "true")
	// The bucket goes with the cluster.
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, bucket, nil, nil), http.StatusOK)
	storeAndDelete(t, lab, doomedType, doomed)
	storeAndDelete(t, lab, standard, defaultPool)
	collect(t, lab)
	if n := count(lab, doomed); n > 0 {
		t.Fatalf("control not established: garbage collection left %d objects in the second pool", n)
	}
	if s := read(t, lab); s != (state{}) {
		t.Fatalf("control not established: garbage collection with both pools: %+v", s)
	}

	// When an object of each pool is deleted, and then the first of the pools.
	storeAndDelete(t, lab, doomedType, doomed)
	lab.Exec("ceph", "osd", "pool", "delete", doomed, doomed, "--yes-i-really-really-mean-it")
	storeAndDelete(t, lab, standard, defaultPool)
	before := read(t, lab)
	collect(t, lab)
	collect(t, lab)

	// Then an affected version never comes to the object of the pool that is left,
	// and a fixed one skips the missing pool and removes it.
	lab.Report(judge(before, read(t, lab)))
}

// storeAndDelete stores an object of 12 MiB with class and deletes it. Its data
// must stay in pool until garbage collection.
func storeAndDelete(t *testing.T, lab *harness.Lab, class, pool string) {
	t.Helper()
	path := bucket + "/" + strings.ToLower(class)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodPut, path, bytes.Repeat([]byte("x"), 12<<20), http.Header{"X-Amz-Storage-Class": {class}}), http.StatusOK)
	harness.S3Require(t, harness.S3Do(t, lab.Ctx, lab.S3, "s3", http.MethodDelete, path, nil, nil), http.StatusNoContent)
	if count(lab, pool) == 0 {
		t.Fatalf("condition not established: the deleted object left no data in %s", pool)
	}
}

// collect runs one pass of garbage collection. The command also succeeds when a shard
// stops at the missing pool.
func collect(t *testing.T, lab *harness.Lab) {
	t.Helper()
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Gateway, "radosgw-admin", "gc", "process", "--include-all")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("gc process: exit code %d %s", code, out)
	if code != 0 {
		t.Fatalf("garbage collection failed with the exit code %d", code)
	}
}

// read counts what garbage collection still has to do and the objects in the
// pool that is not deleted.
func read(t *testing.T, lab *harness.Lab) state {
	t.Helper()
	entries := harness.Decode[[]struct{}](t, string(harness.RGWAdmin(t, lab.Ctx, lab.Gateway, "gc", "list", "--include-all")))
	s := state{Entries: len(entries), Objects: count(lab, defaultPool)}
	t.Logf("%+v", s)
	return s
}

func count(lab *harness.Lab, pool string) int {
	lab.T.Helper()
	return len(strings.Fields(lab.Exec("rados", "--pool", pool, "ls")))
}
