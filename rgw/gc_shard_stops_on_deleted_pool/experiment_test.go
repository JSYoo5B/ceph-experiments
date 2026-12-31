package gc_shard_stops_on_deleted_pool

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type collectionCase struct {
	deletePool bool
	// passes is how often garbage collection runs.
	passes int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestGarbageCollection collects the data of two deleted objects from different pools.
func TestGarbageCollection(t *testing.T) {
	for name, c := range map[string]collectionCase{
		"both pools exist": {
			deletePool: false, passes: 1,
			reproducesOnAffected: false,
		},
		"the pool of the first object has been deleted": {
			deletePool: true, passes: 2,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testGarbageCollection(t, c) })
	}
}

func testGarbageCollection(t *testing.T, c collectionCase) {
	// Given a gateway whose garbage collection has one queue and only runs when the test
	// starts it (setup.yaml). The storage class DOOMED has a data pool of its own.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mon", "mon_allow_pool_delete", "true")
	createBucket(lab)

	// When an object of DOOMED is deleted and then one of STANDARD, so that its entry comes
	// later in the queue. Garbage collection runs after that, and in one case the pool of
	// the first entry does not exist any more.
	storeAndDelete(lab, "DOOMED", doomedPool)
	if c.deletePool {
		lab.Exec("ceph", "osd", "pool", "delete", doomedPool, doomedPool, "--yes-i-really-really-mean-it")
	}
	storeAndDelete(lab, "STANDARD", standardPool)
	before := readQueue(lab)
	requireTwoEntries(t, before)
	for range c.passes {
		collectGarbage(lab)
	}
	after := readQueue(lab)

	// Then the queue and the pool of STANDARD are empty. The defect is reproduced if both
	// are as before, because garbage collection stops at the entry of the missing pool.
	if !c.reproducesOnAffected {
		requireEmpty(t, after)
		requireNoObjects(lab, doomedPool)
		return
	}
	switch after {
	case before:
		lab.Reproduced("garbage collection never removed the data after the entry of the deleted pool")
	case queue{}:
		lab.NotReproduced()
	default:
		t.Fatalf("garbage collection neither stopped nor finished: %+v, then %+v", before, after)
	}
}
