package failback_aborts_secondary_gateway

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestFailback makes the second zone the master and then the first one again.
func TestFailback(t *testing.T) {
	// Given two zones, of which the first is the master and the second syncs its users, also
	// after a new period with the same master.
	lab := harness.Start(t)
	createUser(lab, "first", "tc-start")
	requireSynced(lab, "tc-start")
	admin(lab, "first", "period", "update", "--commit")
	createUser(lab, "first", "tc-period")
	requireSynced(lab, "tc-period")
	start := readPeriod(lab, "first")
	waitForPeriod(lab, start)

	// When the second zone becomes the master while the first is down (failover), and the
	// first then takes over again (failback). Both make a new period.
	stopGateway(lab, "first")
	admin(lab, "second", "zone", "modify", "--master", "--default")
	admin(lab, "second", "period", "update", "--commit", "--yes-i-really-mean-it")
	requireEpoch(t, readPeriod(lab, "second"), start.RealmEpoch+1)
	createUser(lab, "second", "tc-failover")

	pullPeriod(lab, "first", "second")
	admin(lab, "first", "zone", "modify", "--master", "--default")
	admin(lab, "first", "period", "update", "--commit", "--yes-i-really-mean-it")
	failback := readPeriod(lab, "first")
	requireEpoch(t, failback, start.RealmEpoch+2)
	requireNoSyncStatus(t, failback)
	startGateway(lab, "first")
	createUser(lab, "first", "tc-failback")

	// Then the second zone syncs the users of the first again. The defect is reproduced if
	// its gateway aborts at an index out of range, right after it has started to sync the
	// period from before the failover. It then reads the empty list of the next period.
	switch got := waitForUser(lab, "tc-failback"); got {
	case second{Crash: crash{Assertion: outOfRange, Epoch: start.RealmEpoch}}:
		lab.Reproduced("the gateway of the second zone aborts after the failback")
	case second{Running: true, Synced: true}:
		lab.NotReproduced()
	default:
		t.Fatalf("the second zone after the failback: %+v", got)
	}
}
