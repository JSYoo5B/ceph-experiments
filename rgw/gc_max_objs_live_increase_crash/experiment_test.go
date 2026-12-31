package gc_max_objs_live_increase_crash

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestRaiseGCMaxObjs raises the number of garbage collection shards of a running gateway.
func TestRaiseGCMaxObjs(t *testing.T) {
	// Given a gateway that started with the default of 32 shards and runs garbage collection
	// every 10 seconds (setup.yaml). It removes the data of a deleted object.
	lab := harness.Start(t)
	createBucket(lab)
	uploadAndDelete(lab)
	requireCollected(t, waitCollected(lab))

	// When another object is deleted and the option is raised without a restart. The
	// monitors send all options together, so an unrelated one that is set later shows that
	// the gateway got the change. A fixed gateway does not apply it.
	uploadAndDelete(lab)
	lab.Exec("ceph", "config", "set", "client", "rgw_gc_max_objs", "128")
	lab.Exec("ceph", "config", "set", "client", "rgw_list_buckets_max_chunk", "999")
	waitOption(lab, "rgw_list_buckets_max_chunk", "999")
	got := waitCollected(lab)

	// The number is fine if the gateway starts with it.
	restartGateway(lab)
	waitOption(lab, "rgw_gc_max_objs", "128")
	uploadAndDelete(lab)
	requireCollectedAfterRestart(t, waitCollected(lab))

	// Then the gateway has removed the data of the second object. The defect is reproduced if
	// it crashed in garbage collection instead.
	switch {
	case got.crashedInGC():
		lab.Reproduced("the gateway crashed in garbage collection")
	case got.collected():
		lab.NotReproduced()
	default:
		t.Fatalf("the gateway neither crashed in garbage collection nor finished it: %+v", got)
	}
}
