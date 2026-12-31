package flock_upgrade_then_unlock_leaves_held_lock

import (
	_ "embed"
	"strconv"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// lockAndUnlockProgram has two clients in one process, one of which waits in a thread.
//
//go:embed lock_and_unlock_with_two_clients.py
var lockAndUnlockProgram string

type locks struct {
	// UpgradeWaited tells whether A still waited for the exclusive lock after five
	// seconds, and UpgradeInterrupted whether its unlock ended this wait with EINTR.
	UpgradeWaited      bool `json:"upgrade_waited"`
	UpgradeInterrupted bool `json:"upgrade_interrupted"`
	// ExclusiveAfterwards tells whether B got an exclusive lock at the end.
	ExclusiveAfterwards bool `json:"exclusive_afterwards"`
}

func lockAndUnlockWithTwoClients(lab *harness.Lab, upgradeFirst bool) locks {
	lab.T.Helper()
	got := harness.Decode[locks](lab.T, lab.Python(lockAndUnlockProgram, lab.FS.FilesystemName, strconv.FormatBool(upgradeFirst)))
	lab.T.Logf("%+v", got)
	return got
}

func requireUpgradeInterrupted(t *testing.T, l locks) {
	t.Helper()
	if !l.UpgradeWaited || !l.UpgradeInterrupted {
		t.Fatalf("condition not established: the unlock did not interrupt a waiting upgrade: %+v", l)
	}
}

func requireExclusiveLock(t *testing.T, l locks) {
	t.Helper()
	if !l.ExclusiveAfterwards {
		t.Fatalf("control not established: B gets no exclusive lock without an upgrade: %+v", l)
	}
}
