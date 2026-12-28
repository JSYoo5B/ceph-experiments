package snapshot_readdir_eviction_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// snapshotRoot is the directory of the filesystem that holds the case.
	snapshotRoot = "/snapshot-readdir-eviction"
	// snapshotName is the snapshot of snapshotRoot's "dir".
	snapshotName = "s1"
	// snapshotSettle is how long a listing client waits after its lookups
	// before it reads on. A client trims its cache on its tick, once a
	// second by default, so the wait spans several ticks.
	snapshotSettle = 4
	// defaultCache keeps the client_cache_size of the release.
	defaultCache = 0
)

// listingProgram prepares, lists or removes the directories. Each call mounts
// the filesystem with a libcephfs client of its own.
//
//go:embed listing.py
var listingProgram string

// TestCephFSSnapshotListingAcrossCacheEviction reports whether a libcephfs
// handle of a snapshot directory returns entries of the live directory once
// the client's cache trim drops the snapshot's dentries.
func TestCephFSSnapshotListingAcrossCacheEviction(t *testing.T) {
	// Given a snapshot of a directory whose files were then all replaced by
	// files with other names.
	lab := harness.Start(t)
	saved, live := snapshotNames(snapshotPrefix, snapshotEntries), snapshotNames(livePrefix, snapshotEntries)
	c := prepareSnapshot(t, lab, saved, live)

	// When a client reads the first entries of the snapshot, looks up enough
	// other files to push the snapshot out of its small cache, and reads on
	// through the same handle. The control has a cache with room for all.
	control := c.listAcrossLookups(t, "default cache", defaultCache)
	trigger := c.listAcrossLookups(t, "small cache", snapshotCache)

	// Then an affected client goes on with names of the live directory, and a
	// fixed one lists exactly the snapshot.
	lab.Report(judgeSnapshotListings(saved, live, control, trigger))
}

// snapshotCase is the prepared directory with the names in its snapshot and in
// its live state.
type snapshotCase struct {
	lab         *harness.Lab
	saved, live []string
}

// prepareSnapshot makes the directories and the snapshot. They are removed
// before the cluster, also after a failure.
func prepareSnapshot(t *testing.T, lab *harness.Lab, saved, live []string) *snapshotCase {
	t.Helper()
	c := &snapshotCase{lab: lab, saved: saved, live: live}
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Minute)
		defer stop()
		var removed struct {
			Failed []string `json:"failed"`
		}
		if err := c.run(ctx, "remove", defaultCache, &removed); err != nil || len(removed.Failed) > 0 {
			t.Errorf("remove the snapshot and the files: %v, %v", err, removed.Failed)
		}
	})
	var prepared struct{}
	if err := c.run(lab.Ctx, "prepare", defaultCache, &prepared); err != nil {
		t.Fatal(err)
	}
	return c
}

// listAcrossLookups lists the snapshot through one handle of a new client, with
// snapshotOthers lookups elsewhere after the first snapshotFirst entries, and
// then the live directory.
func (c *snapshotCase) listAcrossLookups(t *testing.T, name string, cache int) snapshotListing {
	t.Helper()
	var got snapshotListing
	if err := c.run(c.lab.Ctx, "list", cache, &got); err != nil {
		t.Fatal(err)
	}
	t.Logf("%s: client %d with client_cache_size %d read %d snapshot entries, looked up %d files elsewhere, waited %d s and read on; snapshot dentry dropped in between: %t; readdir requests for the handle: %d, of them without the snapshot in the path: %d; snapshot listing: %s; live listing: %s; client log: %q",
		name, got.Client, got.Cache, got.First, got.Stats, snapshotSettle, got.Trimmed, got.Requests, got.HeadRequests,
		snapshotDiffer(c.saved, c.live, got.Names), snapshotDiffer(c.live, c.saved, got.Live), got.Evidence)
	return got
}

// run is Lab.RunPython with a longer limit, for the thousands of files.
func (c *snapshotCase) run(ctx context.Context, mode string, cache int, into any) error {
	spec, err := json.Marshal(map[string]any{
		"snapshot": snapshotName, "snapshot_names": c.saved, "live_names": c.live, "other_names": snapshotNames("other-", snapshotOthers),
		"first": snapshotFirst, "cache": cache, "settle": snapshotSettle,
	})
	if err != nil {
		return err
	}
	if _, err := c.lab.RunPythonLimited(ctx, harness.PythonLimits{Timeout: 5 * time.Minute, MaxStdout: 4 << 20}, into,
		listingProgram, mode, c.lab.FS.FilesystemName, snapshotRoot, string(spec)); err != nil {
		return fmt.Errorf("%s: %w", mode, err)
	}
	return nil
}
