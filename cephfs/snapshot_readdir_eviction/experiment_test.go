package snapshot_readdir_eviction

import (
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type listingCase struct {
	// cacheSize is the client_cache_size of the client that lists the snapshot. With 0 it
	// keeps the default, which has room for all files.
	cacheSize int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestSnapshotListing lists a snapshot through one handle and looks up other files in
// between.
func TestSnapshotListing(t *testing.T) {
	// The cases share the cluster: each has its own directories and clients, and none
	// changes the cluster.
	lab := harness.Start(t)
	for name, c := range map[string]listingCase{
		"the cache has room for all files": {
			cacheSize:            0,
			reproducesOnAffected: false,
		},
		"the lookups push the snapshot out of the cache": {
			cacheSize:            100,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testSnapshotListing(lab.In(t), c) })
	}
}

func testSnapshotListing(lab *harness.Lab, c listingCase) {
	// Given a snapshot of a directory with 3000 files, which is more than one readdir reply
	// holds. Files with other names have replaced them in the live directory. Another
	// directory has 2000 files.
	root := makeRoot(lab)
	makeFiles(lab, root+"/dir", "snap-", 3000)
	makeFiles(lab, root+"/other", "other-", 2000)
	makeSnapshot(lab, root+"/dir", "s1")
	removeFiles(lab, root+"/dir", "snap-", 3000)
	makeFiles(lab, root+"/dir", "live-", 3000)
	saved, live := fileNames("snap-", 3000), fileNames("live-", 3000)

	// When a client lists the snapshot. One Python program does all of this, because the
	// handle belongs to its client:
	//  1. It opens the snapshot and reads the first 50 names.
	//  2. It looks up the 2000 files of the other directory. Then it waits for 4 seconds, in
	//     which a client with a small cache drops what does not fit, once a second.
	//  3. It reads the other names of the snapshot through the same handle.
	//  4. It lists the live directory.
	got := listSnapshotAcrossLookups(lab, root, "s1", c.cacheSize, 50, 2000, 4*time.Second)
	requireSteps(lab.T, got, 50, 2000)
	if c.cacheSize == 0 {
		requireSnapshotCached(lab.T, got, 3000+2000)
	} else {
		requireSnapshotDropped(lab.T, got, c.cacheSize)
	}
	requireSame(lab.T, "the live directory", compare(got.Live, live, saved))

	// Then the client has listed exactly the snapshot. The defect is reproduced if it goes on
	// with names of the live directory after it has dropped the snapshot from its cache.
	first, all := compare(got.Names[:50], saved, live), compare(got.Names, saved, live)
	if !c.reproducesOnAffected {
		requireSame(lab.T, "the snapshot", all)
		return
	}
	switch {
	case first.onlyWanted() && all.Other > 0:
		lab.Reproduced("a handle of the snapshot goes on with names of the live directory after the client dropped the snapshot from its cache")
	case all.same():
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the listing neither is the snapshot nor goes from it to the live directory: the first names %+v, all names %+v", first, all)
	}
}
