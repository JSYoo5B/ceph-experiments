package pool_created_in_degraded_stretch_mode

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestPoolSize creates one pool with both datacenters and one with only the first.
func TestPoolSize(t *testing.T) {
	// Given a cluster in stretch mode, which keeps two copies in each of the datacenters
	// tc-dc1 and tc-dc2. It has a pool with an object.
	lab := harness.Start(t)
	second := enableStretchMode(lab)
	createPool(lab, "healthy")
	writeObject(lab, "healthy")

	// When tc-dc2 fails, another pool with an object is created, and tc-dc2 returns.
	stopDatacenter(lab, second)
	waitDegraded(lab, true)
	createPool(lab, "degraded")
	writeObject(lab, "degraded")
	startDatacenter(lab, second)
	waitDegraded(lab, false)

	// Then both pools keep four copies and serve their objects. The defect is reproduced if
	// the pool from the failure keeps two copies and its object cannot be read, because its
	// placement groups need both datacenters, and all copies are in one of them.
	recovered := pool{Size: 4, MinSize: 2, Readable: true}
	requirePool(t, readPool(lab, "healthy"), recovered)
	switch got := readPool(lab, "degraded"); got {
	case pool{Size: 2, MinSize: 2, Readable: false}:
		lab.Reproduced("a pool that was created without one datacenter keeps half its copies and serves no I/O after the return")
	case recovered:
		lab.NotReproduced()
	default:
		t.Fatalf("the pool neither recovers nor keeps half its copies without I/O: %+v", got)
	}
}
