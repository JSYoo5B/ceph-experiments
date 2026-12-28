package statfs_mixed_quota_test

import (
	"context"
	_ "embed"
	"encoding/json"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// statfsRoot is the directory of the filesystem that holds the layout.
const statfsRoot = "/statfs-mixed-quota"

// statfsProgram makes, observes or removes the directories of a layout. Each
// call mounts the filesystem with a libcephfs client of its own.
//
//go:embed statfs.py
var statfsProgram string

// TestCephFSStatfsWithNestedByteAndFileQuotas reports whether libcephfs
// statfs at a directory that has only a file quota, below a directory that
// has a byte quota, reports the data pool instead of the byte quota.
func TestCephFSStatfsWithNestedByteAndFileQuotas(t *testing.T) {
	// Given a directory with a file quota below one with a byte quota, and
	// control directories with a byte quota, both quotas or none.
	lab := harness.Start(t)
	preparer := prepareLayout(t, lab, statfsLayout)

	// When a fresh mount calls statfs at each directory.
	report := observeLayout(t, lab, statfsLayout)
	if report.Client == preparer {
		t.Fatalf("condition not established: the observing client is the preparing client %d", preparer)
	}

	// Then an affected client reports the data pool at the directory with the
	// file quota, and a fixed one the byte quota of its parent.
	lab.Report(judgeStatfs(statfsLayout, report))
}

// prepareLayout makes the directories with their quotas and files and returns
// the client that did. They are removed before the cluster, also after a
// failure.
func prepareLayout(t *testing.T, lab *harness.Lab, layout []statfsSpec) uint64 {
	t.Helper()
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
		defer stop()
		var removed struct {
			Failed []string `json:"failed"`
		}
		if _, err := runStatfs(ctx, lab, "remove", layout, &removed); err != nil || len(removed.Failed) > 0 {
			t.Errorf("remove the layout: %v, %v", err, removed.Failed)
		}
	})
	var prepared statfsReport
	if _, err := runStatfs(lab.Ctx, lab, "prepare", layout, &prepared); err != nil {
		t.Fatalf("prepare the layout: %v", err)
	}
	return prepared.Client
}

// observeLayout waits until the recursive bytes of every directory are those of
// the layout and then reads each directory once.
func observeLayout(t *testing.T, lab *harness.Lab, layout []statfsSpec) statfsReport {
	t.Helper()
	var report statfsReport
	raw, err := runStatfs(lab.Ctx, lab, "observe", layout, &report)
	if err != nil {
		t.Fatalf("observe the layout: %v", err)
	}
	t.Logf("observed: %s", raw)
	return report
}

func runStatfs(ctx context.Context, lab *harness.Lab, mode string, layout []statfsSpec, into any) (string, error) {
	spec, err := json.Marshal(map[string]any{"dirs": layout, "file_bytes": statfsFileBytes, "deadline_seconds": 90})
	if err != nil {
		return "", err
	}
	return lab.RunPython(ctx, into, statfsProgram, mode, lab.FS.FilesystemName, statfsRoot, string(spec))
}
