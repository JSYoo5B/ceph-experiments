package pool_mksnap_on_fs_pool_breaks_snapshots

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// size is the length of the files, which have only one letter.
const size = 4 << 20

// TestPoolSnapshotOfFilesystem overwrites a file after a CephFS snapshot, when someone has
// tried to create a snapshot of the whole data pool.
func TestPoolSnapshotOfFilesystem(t *testing.T) {
	// Given a filesystem whose snapshots keep the data of an overwritten file.
	lab := harness.Start(t)
	writeFile(lab, "/before/file", "A", size)
	createSnapshot(lab, "/before", "snapshot")
	writeFile(lab, "/before/file", "B", size)
	requireLetters(t, readFile(lab, "/before/.snap/snapshot/file"), "A", size)

	// When someone asks for a snapshot of the data pool, and another file is overwritten
	// after a CephFS snapshot in the same way.
	status := exitStatus(lab, "ceph", "osd", "pool", "mksnap", dataPool(lab), "pool-snapshot")
	writeFile(lab, "/after/file", "A", size)
	createSnapshot(lab, "/after", "snapshot")
	writeFile(lab, "/after/file", "B", size)
	got := readFile(lab, "/after/.snap/snapshot/file")

	// Then the monitor has refused the pool snapshot, and the CephFS snapshot has the old
	// data. The defect is reproduced if the monitor has accepted it, and the CephFS snapshot
	// has the data that was written later.
	switch {
	case status == 0 && got.only("B", size):
		lab.Reproduced("a CephFS snapshot returns newer data after a snapshot of the data pool")
	case status == notSupported && got.only("A", size):
		lab.NotReproduced()
	default:
		t.Fatalf("mksnap ended with %d, and the CephFS snapshot after it has the letters %v", status, got)
	}
}
