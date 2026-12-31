package flock_upgrade_then_unlock_leaves_held_lock

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type unlockCase struct {
	// upgradeFirst makes client A wait for an exclusive lock when it unlocks the file.
	upgradeFirst bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestUnlock unlocks a file on which two clients have a shared lock.
func TestUnlock(t *testing.T) {
	for name, c := range map[string]unlockCase{
		"A unlocks while it only has the shared lock": {
			upgradeFirst:         false,
			reproducesOnAffected: false,
		},
		"A unlocks while it waits for an exclusive lock": {
			upgradeFirst:         true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testUnlock(t, c) })
	}
}

func testUnlock(t *testing.T, c unlockCase) {
	// Given a filesystem.
	lab := harness.Start(t)

	// When two clients lock and unlock a file. One Python program does all of this,
	// because the locks end with the process of the clients:
	//  1. A and B take a shared lock.
	//  2. With upgradeFirst, A asks for an exclusive lock and has to wait for B.
	//  3. A unlocks the file, which also ends its wait.
	//  4. B unlocks the file.
	//  5. B asks for an exclusive lock for 30 seconds.
	got := lockAndUnlockWithTwoClients(lab, c.upgradeFirst)
	if c.upgradeFirst {
		requireUpgradeInterrupted(t, got)
	}

	// Then nobody has a lock any more, and B gets the exclusive one. The defect is
	// reproduced if it does not, because the shared lock of A is still there.
	if !c.reproducesOnAffected {
		requireExclusiveLock(t, got)
		return
	}
	if got.ExclusiveAfterwards {
		lab.NotReproduced()
	} else {
		lab.Reproduced("no client gets an exclusive lock, although all have unlocked the file")
	}
}
