package readdir_after_snapdiff

import (
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type namesCase struct {
	// The client writes to the file changed between the two snapshots.
	unchanged, changed string
	// sameHash tells whether both names have the same dentry hash. The test reads that
	// back from the positions in the listing.
	sameHash bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestListingAfterSnapdiff lists a snapshot before and after the same client has read what
// has changed since an older one.
func TestListingAfterSnapdiff(t *testing.T) {
	// The cases share the cluster: each has a directory, snapshots and clients of its own,
	// and none changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]namesCase{
		"names with different hashes": {
			unchanged: "plain_first", changed: "plain_second", sameHash: false,
			reproducesOnAffected: false,
		},
		"names with the same hash": {
			unchanged: "collision_2379", changed: "collision_2690", sameHash: true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testListing(lab.In(t), c) })
	}
}

func testListing(lab *harness.Lab, c namesCase) {
	// Given a directory "sub" with two files and two snapshots, s1 and s2, of its parent.
	// One file has been written to between them.
	parent := caseDirectory(lab)
	both := []string{c.unchanged, c.changed}
	createFiles(lab, parent, "sub", both)
	createSnapshot(lab, parent, "s1")
	writeFile(lab, parent+"/sub/"+c.changed, "written between the snapshots")
	createSnapshot(lab, parent, "s2")

	// When one client lists "sub" in s2 twice and reads the snapdiff in between. One
	// Python program does all of this, because the client has to keep its cache:
	//  1. It lists "sub" in s2.
	//  2. It reads the snapdiff of "sub" from s1 to s2.
	//  3. It lists "sub" in s2 again.
	got := listDiffAndListAgain(lab, parent, "sub", "s1", "s2")
	requireListing(lab.T, got.Before, both)
	requireHashes(lab.T, got.Before, c.sameHash, c.changed)
	requireDiff(lab.T, got.Diff, c.changed)
	requireListing(lab.T, listWithNewClient(lab, parent+"/.snap/s2/sub"), both)

	// Then the second listing has both names, like the first one and that of a new client.
	// The defect is reproduced if it lacks only the changed one, whose cached position the
	// snapdiff has overwritten.
	if !c.reproducesOnAffected {
		requireListingAgain(lab.T, got.After, both)
		return
	}
	switch names := namesOf(got.After); {
	case slices.Equal(names, []string{c.unchanged}):
		lab.Reproduced("after a snapdiff, the same client lists the snapshot without the changed name")
	case sameNames(names, both):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the second listing neither has both names nor lacks only %s: %s", c.changed, positions(got.After))
	}
}
