package retained_snapshot_full_pool

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const subvolume, snapshot = "retained-full", "checkpoint"

// TestRemovalWithRetainedSnapshot removes a subvolume but not its snapshot while the cluster
// is full.
func TestRemovalWithRetainedSnapshot(t *testing.T) {
	// Given a subvolume with a snapshot, whose live file has another content than the one in
	// the snapshot.
	lab := harness.Start(t)
	fs := lab.FS.FilesystemName
	lab.Exec("ceph", "fs", "subvolume", "create", fs, subvolume)
	live := lab.Exec("ceph", "fs", "subvolume", "getpath", fs, subvolume)
	writeFile(lab, live+"/data", "snapshot content")
	lab.Exec("ceph", "fs", "subvolume", "snapshot", "create", fs, subvolume, snapshot)
	writeFile(lab, live+"/data", "live content")
	saved := lab.Exec("ceph", "fs", "subvolume", "snapshot", "getpath", fs, subvolume, snapshot)
	before := readSubvolume(lab, live, saved)
	requireComplete(t, before, live, saved)

	// When the removal cannot write its metadata, because ratios below the few bytes in the
	// cluster make it full. After that the cluster has space again.
	restore := fillCluster(lab, ceph.FullRatios{NearFull: .0001, BackfillFull: .0002, Full: .0003})
	removal := runCeph(lab, "fs", "subvolume", "rm", fs, subvolume, "--retain-snapshots")
	requireNoSpaceForMetadata(t, removal)
	restore()
	after := readSubvolume(lab, live, saved)
	retry := runCeph(lab, "fs", "subvolume", "rm", fs, subvolume, "--retain-snapshots")

	// Then the first removal has changed nothing, and the second one retains the snapshot.
	// The defect is reproduced if the live directory is gone, although the metadata still
	// names it, and no command finds the subvolume any more.
	switch {
	case after == before.withoutLiveDirectory() && retry.Errno == enoent:
		lab.Reproduced("the live directory is gone after the failed removal, and the metadata still names it")
	case after == before && retry.ok():
		requireRetained(t, readSubvolume(lab, live, saved), before)
		removeSnapshot(lab)
		lab.NotReproduced()
	default:
		t.Fatalf("the failed removal neither lost only the live directory nor changed nothing: %+v, before %+v; second removal: %+v", after, before, retry)
	}
}
