package readdir_skips_name_at_fragment_boundary

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// boundary is a name whose hash is boundaryHash, the middle of all hashes. When the
	// MDS splits a directory, a fragment starts there.
	boundary     = "f3334831"
	boundaryHash = 0x800000
)

// others are names whose hashes are all greater than boundaryHash, so the fragments before
// it are empty.
var others = []string{
	"f0", "f1", "f2", "f3", "f4", "f5", "f7", "f9", "f10", "f11",
	"f12", "f15", "f16", "f18", "f19", "f20", "f22", "f23", "f24", "f25",
}

// TestListingOfSplitDirectory lists a directory in which a fragment starts at one of the
// names.
func TestListingOfSplitDirectory(t *testing.T) {
	// Given a directory in one fragment, of which a new client lists all names, and an MDS
	// that splits every directory with more than three names from now on.
	lab := harness.Start(t)
	all := append([]string{boundary}, others...)
	createFiles(lab, "/whole", all)
	createSnapshot(lab, "/whole", "snapshot")
	snapshot, live := listBoth(lab, "/whole/.snap/snapshot", "/whole")
	requireNames(t, snapshot, all)
	requireNames(t, live, all)
	lab.Exec("ceph", "config", "set", "mds", "mds_bal_split_size", "3")
	lab.Exec("ceph", "config", "set", "mds", "mds_bal_merge_size", "0")

	// When a directory with the same names has been split at the boundary, and a new client
	// lists it. The snapshot comes first, so that nothing of the directory is cached.
	createFiles(lab, "/split", all)
	waitFragmentAt(lab, "/split", boundaryHash)
	createSnapshot(lab, "/split", "snapshot")
	snapshot, live = listBoth(lab, "/split/.snap/snapshot", "/split")

	// Then it gets all names. The defect is reproduced if both listings lack only the name
	// at the boundary.
	switch {
	case sameNames(snapshot, others) && sameNames(live, others):
		lab.Reproduced("a listing without an error lacks the name at the start of a fragment")
	case sameNames(snapshot, all) && sameNames(live, all):
		lab.NotReproduced()
	default:
		t.Fatalf("the listings neither have all names nor lack only %s: snapshot %q, live %q", boundary, snapshot, live)
	}
}
