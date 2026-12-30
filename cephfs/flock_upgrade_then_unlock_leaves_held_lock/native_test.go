package flock_upgrade_then_unlock_leaves_held_lock_test

import (
	_ "embed"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

//go:embed locks.py
var locks string

// TestUnlock reports whether a lock outlives the unlock of a client that waits for an upgrade.
func TestUnlock(t *testing.T) {
	// Given a filesystem with two clients that have a shared lock on one file.
	lab := harness.Start(t)

	// When one of them waits for an exclusive lock and unlocks the file meanwhile, and the
	// other one unlocks it too.
	o := harness.Decode[observation](t, lab.Python(locks, lab.FS.FilesystemName))
	t.Logf("%+v", o)
	if !o.Control || !o.Waited || !o.Interrupted {
		t.Fatal("control or condition not established")
	}

	// Then the other one gets no exclusive lock on an affected version, but does on a fixed
	// one.
	lab.Report(judge(o))
}
