package fast_ec_truncate_stripe_aligned

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type truncateCase struct {
	// optimizations sets allow_ec_optimizations on the pool.
	optimizations bool
	// size is what the truncate leaves of the object. The two data shards hold a stripe of
	// 8192 bytes, with the default stripe unit of 4 KiB.
	size int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestFastECTruncate truncates an object of an erasure coded pool.
func TestFastECTruncate(t *testing.T) {
	for name, c := range map[string]truncateCase{
		"to a part of a stripe with optimizations": {
			optimizations: true, size: 6000,
			reproducesOnAffected: false,
		},
		"to a whole stripe without optimizations": {
			optimizations: false, size: 8192,
			reproducesOnAffected: false,
		},
		"to a whole stripe with optimizations": {
			optimizations: true, size: 8192,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testTruncate(t, c) })
	}
}

func testTruncate(t *testing.T, c truncateCase) {
	// Given an erasure coded pool with two data shards, one coding shard and overwrites, and
	// an object of 16 KiB in it.
	lab := harness.Start(t)
	createErasureCodedPool(lab)
	if c.optimizations {
		lab.Exec("ceph", "osd", "pool", "set", pool, "allow_ec_optimizations", "true")
		lab.WaitClean(lab.Site)
	}
	content := payload(16384)
	writeObject(lab, "object", content)

	// When the object is truncated.
	answered := truncate(lab, "object", c.size)

	// Then it has its first bytes. The defect is reproduced if an OSD aborts while it plans
	// the write, and the client gets no answer.
	osds := readOSDs(lab)
	if !c.reproducesOnAffected {
		requireDone(t, answered, osds)
		requireContent(lab, "object", content[:c.size])
		return
	}
	switch {
	case !answered && abortedInWritePlan(osds):
		lab.Reproduced("an OSD aborted while it planned the truncate and the operation got no answer")
	case answered && allRun(osds):
		requireContent(lab, "object", content[:c.size])
		lab.NotReproduced()
	default:
		t.Fatalf("the truncate has the answer %t, but the OSDs are: %+v", answered, osds)
	}
}
