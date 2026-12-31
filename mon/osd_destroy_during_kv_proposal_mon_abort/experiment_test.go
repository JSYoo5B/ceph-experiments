package osd_destroy_during_kv_proposal_mon_abort

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestDestroyDuringProposal destroys an OSD while the monitors commit the change of a
// config-key.
func TestDestroyDuringProposal(t *testing.T) {
	// Given two stopped OSDs with a config-key each, which a destruction has to remove. A
	// packet of the leader needs two seconds to the other monitors, so a change stays on its
	// way for this time. Without another change one of the OSDs can be destroyed.
	lab := harness.Start(t)
	stopOSD(lab, 1)
	stopOSD(lab, 2)
	lab.Exec("ceph", "config-key", "set", "daemon-private/osd.1/probe", "1")
	lab.Exec("ceph", "config-key", "set", "daemon-private/osd.2/probe", "1")
	leader := findLeader(lab)
	delayPacketsToOtherMonitors(lab, leader, 2*time.Second)
	requireDestroyed(t, destroyOSD(lab, leader, 1))
	requireRunning(t, readMonitor(lab, leader))
	time.Sleep(5 * time.Second)

	// When the other one is destroyed during the change of a config-key. One Python program
	// does both, because the time between them decides whether they meet:
	//  1. A client sets a new config-key.
	//  2. 1.5 seconds later another client destroys the OSD.
	// Both send a command again that gets EAGAIN.
	got := setKeyAndDestroyOSD(lab, leader, "tc-probe", 1500*time.Millisecond, 2)

	// Then the leader does one after the other. The defect is reproduced if it aborts,
	// because the service of the config-keys has nothing that it could propose. The EAGAIN
	// shows that the destruction met the change.
	switch mon := readMonitor(lab, leader); {
	case !mon.Running && mon.Crash == "have_pending":
		lab.Reproduced("the leader aborted on the destruction of an OSD")
	case mon.Running && mon.Crash == "" && got.Set.succeeded() && got.Destroy.succeeded() && got.Destroy.Refused > 0:
		lab.NotReproduced()
	default:
		t.Fatalf("the leader ended for another reason, a command failed or the two did not meet: %+v, %v", mon, got)
	}
}
