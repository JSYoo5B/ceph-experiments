package ec_truncate_zero_then_up_abort_test

import (
	_ "embed"
	"errors"
	"io"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// truncateTwice writes an object, truncates it to 0 and to 4 KiB, and reads it.
//
//go:embed truncate_twice.py
var truncateTwice string

// TestTruncateZeroThenUp reports whether one write operation that truncates an
// object to 0 and then to a larger size aborts the OSDs of an erasure coded
// pool.
func TestTruncateZeroThenUp(t *testing.T) {
	// Given an erasure coded pool with overwrites that does both truncates in two
	// operations, and a replicated pool that does them in one.
	lab := harness.Start(t)
	createErasureCodedPool(t, lab, "erasure")
	if r := truncate(t, lab, "erasure", "apart"); !r.done() {
		t.Fatalf("control not established: two operations on the erasure coded pool: %+v", r)
	}
	if r := truncate(t, lab, "replicated", "together"); !r.done() {
		t.Fatalf("control not established: one operation on the replicated pool: %+v", r)
	}

	// When one operation on the erasure coded pool does both.
	r := truncate(t, lab, "erasure", "together")

	// Then an affected primary OSD aborts on the pair of sizes, and a fixed one
	// leaves an object of 4 KiB of zeros.
	lab.Report(judge(r, readOSDs(t, lab)))
}

// createErasureCodedPool creates a pool with two data shards and one coding
// shard that serves I/O also without one of them.
func createErasureCodedPool(t *testing.T, lab *harness.Lab, name string) {
	t.Helper()
	if _, err := lab.Cluster.CreatePool(lab.Ctx, ceph.PoolConfig{
		Name: name, Application: "rados", PGNum: 8, MinSize: 2,
		ErasureCode: &ceph.ErasureCodeConfig{K: 2, M: 1, AllowOverwrites: true},
	}); err != nil {
		t.Fatal(err)
	}
	lab.WaitClean(lab.Site)
}

// truncate truncates an object of pool twice, "together" in one operation or
// "apart" in two. The object has the name of the variant.
func truncate(t *testing.T, lab *harness.Lab, pool, how string) truncated {
	t.Helper()
	r := harness.Decode[truncated](t, lab.Python(truncateTwice, pool, how, how))
	t.Logf("%s, %s: %+v", pool, how, r)
	return r
}

// readOSDs reads the state and the log of every OSD. ceph-osd is the first
// process of its container, so the container stops with it.
func readOSDs(t *testing.T, lab *harness.Lab) []osd {
	t.Helper()
	containers, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	var osds []osd
	for _, c := range containers {
		state, err := c.State(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		logs, err := c.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		o := osd{ID: c.ID, Running: state.Running, Assertion: failedAssertion(string(log))}
		t.Logf("%+v, exit code %d", o, state.ExitCode)
		osds = append(osds, o)
	}
	return osds
}
