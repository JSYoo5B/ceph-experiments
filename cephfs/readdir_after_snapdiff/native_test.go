package readdir_after_snapdiff_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// snapdiffRoot is the directory of the filesystem that holds the case.
const snapdiffRoot = "/readdir-after-snapdiff"

// snapdiffDir is one directory of the case: <root>/<Name> is snapshotted
// twice, and <root>/<Name>/sub holds the two files. Changed is the file
// that is written to between the snapshots.
type snapdiffDir struct {
	Name    string   `json:"name"`
	Files   []string `json:"files"`
	Changed string   `json:"changed"`
}

var (
	// The two names have the same dentry hash under the default
	// (rjenkins) directory hash; the test reads that back from the
	// positions the client reports.
	snapdiffTrigger = snapdiffDir{Name: "trigger", Files: []string{"collision_2379", "collision_2690"}, Changed: "collision_2690"}
	snapdiffControl = snapdiffDir{Name: "control", Files: []string{"plain_first", "plain_second"}, Changed: "plain_second"}
)

// snapdiffProgram prepares, lists or removes the directories. Each call mounts
// the filesystem with a libcephfs client of its own.
//
//go:embed snapdiff.py
var snapdiffProgram string

// TestCephFSListingAfterSnapdiff reports whether a libcephfs mount that
// read a snapdiff of a snapshot directory loses an entry when it lists the
// snapshot again.
func TestCephFSListingAfterSnapdiff(t *testing.T) {
	// Given two snapshots of a directory whose two names share a dentry hash,
	// with a write to the second name in between. The control directory has
	// names with different hashes.
	lab := harness.Start(t)
	preparer := prepareSnapshots(t, lab)

	// When one mount lists the second snapshot, reads the snapdiff between the
	// two and lists the second snapshot again. A fresh mount only lists it.
	warm := runSnapdiff[dirRun](t, lab, "warm")
	fresh := runSnapdiff[[]dirEntry](t, lab, "fresh")
	requireThreeClients(t, preparer, warm.Client, fresh.Client)

	// Then an affected client leaves the changed name out of its second
	// listing, and a fixed one lists both names.
	lab.Report(judgeAfterSnapdiff(snapdiffTrigger.Files, snapdiffControl.Files, snapdiffTrigger.Changed, snapdiffControl.Changed,
		warm.Trigger, warm.Control, fresh.Trigger, fresh.Control))
}

// snapdiffReport is what one mount reports of each directory.
type snapdiffReport[T any] struct {
	Client  uint64 `json:"client"`
	Trigger T      `json:"trigger"`
	Control T      `json:"control"`
}

// prepareSnapshots makes the directories with their snapshots and returns the
// client that did. They are removed before the cluster, also after a failure.
func prepareSnapshots(t *testing.T, lab *harness.Lab) uint64 {
	t.Helper()
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Minute)
		defer stop()
		var removed struct {
			Failed []string `json:"failed"`
		}
		if _, err := runSnapdiffMode(ctx, lab, "remove", &removed); err != nil || len(removed.Failed) > 0 {
			t.Errorf("remove the snapshots and the files: %v, %v", err, removed.Failed)
		}
	})
	return runSnapdiff[struct{}](t, lab, "prepare").Client
}

// runSnapdiff runs one mode of the program on a mount of its own.
func runSnapdiff[T any](t *testing.T, lab *harness.Lab, mode string) snapdiffReport[T] {
	t.Helper()
	var report snapdiffReport[T]
	raw, err := runSnapdiffMode(lab.Ctx, lab, mode, &report)
	if err != nil {
		t.Fatalf("%s: %v", mode, err)
	}
	t.Logf("%s: %s", mode, raw)
	return report
}

func runSnapdiffMode(ctx context.Context, lab *harness.Lab, mode string, into any) (string, error) {
	dirs, err := json.Marshal([]snapdiffDir{snapdiffTrigger, snapdiffControl})
	if err != nil {
		return "", err
	}
	return lab.RunPythonLimited(ctx, harness.PythonLimits{MaxStdout: 1 << 20}, into, snapdiffProgram, mode, lab.FS.FilesystemName, snapdiffRoot, string(dirs))
}

// requireThreeClients requires that the three steps ran on different mounts, so
// that only the warm one has a cache from before its second listing.
func requireThreeClients(t *testing.T, prepared, warm, fresh uint64) {
	t.Helper()
	if warm == 0 || fresh == 0 || warm == fresh || warm == prepared || fresh == prepared || prepared == 0 {
		t.Fatalf("expected distinct preparation, warm and fresh clients, got %d, %d, %d", prepared, warm, fresh)
	}
}
