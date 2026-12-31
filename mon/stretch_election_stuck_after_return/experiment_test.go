package stretch_election_stuck_after_return

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestReturn stops the datacenter with the monitors of the lowest ranks and starts it again.
func TestReturn(t *testing.T) {
	// Given a cluster in stretch mode with two monitors in each of the datacenters tc-dc1 and
	// tc-dc2. The monitors of tc-dc2 have been down for two minutes, which lowers their
	// connection scores. As the control, all five form a quorum after this.
	lab := harness.Start(t)
	first, second := enableStretchMode(lab)
	stopMonitors(lab, second.Mons...)
	time.Sleep(2 * time.Minute)
	startMonitors(lab, second.Mons...)
	if !waitQuorum(lab) {
		t.Fatal("control not established: the monitors of tc-dc2 do not join the quorum again")
	}

	// When all of tc-dc1 fails for a shorter time, the cluster enters the degraded stretch
	// mode, and the monitors of tc-dc1 return one after the other. They still have the best
	// scores. The first one is connected to all others again when the return of the second one
	// starts an election.
	stopDatacenter(lab, first)
	waitDegraded(lab)
	requireBetterScores(lab, first, second)
	startMonitors(lab, first.Mons[0])
	time.Sleep(30 * time.Second)
	t.Logf("with the first monitor of tc-dc1: %+v", readViews(lab))
	startMonitors(lab, first.Mons[1])

	// Then all five monitors form a quorum. The defect is reproduced if they do not within
	// three minutes and still hold one election after the other, because they disagree on who
	// may lead.
	if waitQuorum(lab) {
		lab.NotReproduced()
		return
	}
	requireElections(lab)
	lab.Reproduced("the elections do not end after the return of the monitors of a datacenter")
}
