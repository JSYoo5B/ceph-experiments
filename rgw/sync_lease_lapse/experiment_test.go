package sync_lease_lapse

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestDataSyncAfterLeaseLapse lets the leases of the data sync expire while its reads wait
// for an answer of the other zone.
func TestDataSyncAfterLeaseLapse(t *testing.T) {
	// Given two zones, of which the destination learns of new objects only from the data log
	// of the source. It syncs each of the 128 shards of this log under a lease of 30 seconds.
	// As controls, it catches up after a pause of its own gateway that is longer than the
	// lease, and after reads that waited for the source for less than the lease.
	lab := harness.Start(t)
	z := connectZones(lab)
	z.requireIdleControl(36 * time.Second)
	z.requireShortControl(8 * time.Second)

	// When reads of the data log get new entries, but only after more than the lease:
	// objects are written while the destination is paused, so that it reads their entries
	// later, and then the source is paused until the leases have expired. As soon as 100
	// reads wait, the gateway runs no other part of the sync and cannot renew a lease.
	round := z.newRound("lapse")
	z.pause("destination")
	z.writeObjects(round)
	z.pause("source")
	running := z.resume("destination")
	z.waitForBlockedReads(running, 100)
	z.resumeAfter(round, "source", 36*time.Second)

	// Then the destination catches up by itself. The defect is reproduced if it does not,
	// because every shard that is behind has gone on after the entries that it had read,
	// without processing them. A restart of its gateway repairs this: the shards then go on
	// from their stored markers.
	after := z.waitForCatchUp(round, 3*time.Minute)
	traces := z.readTraces(round, after)
	z.requireSameProcesses(round)
	requireLeaseLostDuringRead(t, round, traces)
	switch {
	case after.caughtUp():
		lab.NotReproduced()
	case after.onlySkippedEntries(round, traces):
		z.requireNoSyncErrors()
		z.requireRestartRepairs(round, 5*time.Minute)
		lab.Reproduced("shards of the destination skip the entries that they had read when their lease expired, and the objects are missing until its gateway restarts")
	default:
		t.Fatalf("the destination is behind, but not only because of skipped entries: %s", after)
	}
}
