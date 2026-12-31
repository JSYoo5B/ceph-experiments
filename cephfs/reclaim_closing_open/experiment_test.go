package reclaim_closing_open

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// uuid is the UUID of the client whose session is taken over.
const uuid = "closing-open"

type reclaimCase struct {
	// pauseOSDs keeps the MDS from finishing the close of a session, because it cannot write
	// its journal.
	pauseOSDs bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestReclaim takes over the UUID of a client and mounts with it.
func TestReclaim(t *testing.T) {
	// Each case has its own cluster, because one pauses the OSDs.
	for name, c := range map[string]reclaimCase{
		"the session of the reclaimer closes at once": {
			pauseOSDs:            false,
			reproducesOnAffected: false,
		},
		"the session of the reclaimer is still closing": {
			pauseOSDs:            true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testReclaim(t, c) })
	}
}

func testReclaim(t *testing.T, c reclaimCase) {
	// Given a filesystem with one MDS that logs what happens to its sessions.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mds", "debug_mds", "10")

	// When a client takes over the UUID of another one and mounts. One Python program does
	// all of this, because the sessions belong to its libcephfs handles:
	//  1. A target mounts with the UUID.
	//  2. A reclaimer resets the UUID with ceph_start_reclaim, which ends the session of the
	//     target. The reclaimer has a session without a UUID.
	//  3. With pauseOSDs, "ceph osd pause" stops the journal of the MDS.
	//  4. The reclaimer adopts the UUID with ceph_set_uuid. This closes its session, for
	//     which it waits for at most 10 seconds (client_shutdown_timeout).
	//  5. The reclaimer mounts, which opens a session with the UUID.
	//  6. With pauseOSDs, "ceph osd unpause" follows 15 seconds later. The mount has a
	//     limit of 30 seconds.
	got := reclaimAndMount(lab, uuid, c.pauseOSDs, 10*time.Second, 15*time.Second)
	log := readSessionLog(lab, got.Reclaimer)
	requireReclaimed(t, got, uuid)
	if c.pauseOSDs {
		requireStillClosing(t, got, 10*time.Second)
		requireCloseRequest(t, log, got.Reclaimer)
	}

	// Then the mount succeeds, if necessary after the MDS has finished the close. The defect
	// is reproduced if the MDS refuses it, because it takes the closing session of the
	// client itself for another one with the same UUID.
	if !c.reproducesOnAffected {
		requireClosedAtOnce(t, got, 10*time.Second)
		requireMounted(t, got, uuid)
		return
	}
	refused := log.refusedAsDuplicate(got.Reclaimer, uuid)
	switch {
	case got.refusedDuringPause() && refused:
		lab.Reproduced("an open on the client's own closing session was rejected as a duplicated session uuid")
	case got.waitedDuringPause() && got.mounted(uuid) && log.openedAfterClose(got.Reclaimer) && !refused:
		lab.NotReproduced()
	default:
		t.Fatalf("the mount neither was refused as a duplicate nor waited for the close: refusal in the MDS log %t, open after the close %t, %+v", refused, log.openedAfterClose(got.Reclaimer), got)
	}
}
