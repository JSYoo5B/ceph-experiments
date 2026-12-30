package fast_ec_truncate_stripe_aligned_test

import (
	_ "embed"
	"errors"
	"io"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const (
	// stripe is what the two data shards hold with the default stripe unit of
	// 4 KiB.
	stripe = 8192
	// partial ends inside the first stripe.
	partial = 6000
)

// truncateObject writes 16 KiB, truncates the object and reads it.
//
//go:embed truncate.py
var truncateObject string

// TestFastECTruncate reports whether a truncate to a whole stripe aborts the
// OSDs of an erasure coded pool with optimizations.
func TestFastECTruncate(t *testing.T) {
	// Given a pool with optimizations that truncates an object to a part of a
	// stripe, and a pool without them that truncates one to a whole stripe.
	lab := harness.Start(t)
	createErasureCodedPool(t, lab, "plain")
	createErasureCodedPool(t, lab, "optimized")
	lab.Exec("ceph", "osd", "pool", "set", "optimized", "allow_ec_optimizations", "true")
	lab.WaitClean(lab.Site)
	if r := truncate(t, lab, "optimized", partial); !r.done(partial) {
		t.Fatalf("control not established: a partial stripe on the optimized pool: %+v", r)
	}
	if r := truncate(t, lab, "plain", stripe); !r.done(stripe) {
		t.Fatalf("control not established: a whole stripe on the plain pool: %+v", r)
	}

	// When an object of the optimized pool is truncated to a whole stripe.
	r := truncate(t, lab, "optimized", stripe)

	// Then an affected primary OSD aborts while it plans the write, and a fixed
	// one leaves the first 8 KiB.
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

// truncate truncates an object of pool to size. The object has the name of the
// size.
func truncate(t *testing.T, lab *harness.Lab, pool string, size int) truncated {
	t.Helper()
	r := harness.Decode[truncated](t, lab.Python(truncateObject, pool, strconv.Itoa(size), strconv.Itoa(size)))
	t.Logf("%s, to %d: %+v", pool, size, r)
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
		o := osd{ID: c.ID, Running: state.Running, Crash: crashReport(string(log))}
		t.Logf("osd.%d running %t, exit code %d, crash report:\n%s", o.ID, o.Running, state.ExitCode, o.Crash)
		osds = append(osds, o)
	}
	return osds
}
