package pool_mksnap_on_fs_pool_breaks_snapshots_test

import (
	_ "embed"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

//go:embed snapshot.py
var snapshotProgram string

// TestPoolSnapshotOfFilesystem reports whether CephFS snapshots return newer data
// after a snapshot of the data pool.
func TestPoolSnapshotOfFilesystem(t *testing.T) {
	// Given a filesystem whose snapshots keep the data of an overwritten file.
	lab := harness.Start(t)
	name := lab.FS.FilesystemName
	pool := dataPool(t, lab, name)
	o := observation{Before: harness.Decode[contents](t, lab.Python(snapshotProgram, name, "/before"))}

	// When someone creates a snapshot of its data pool, and then a file is overwritten
	// after another CephFS snapshot.
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: []string{"ceph", "osd", "pool", "mksnap", pool, "tc-pool-snapshot"}, Timeout: time.Minute, MaxStdout: 16 << 10, MaxStderr: 16 << 10, Label: "mksnap",
	})
	if err != nil {
		t.Fatal(err)
	}
	o.ExitCode = result.ExitCode
	o.After = harness.Decode[contents](t, lab.Python(snapshotProgram, name, "/after"))

	// Then an affected version has accepted the command, and the CephFS snapshot has
	// the new data. A fixed one has refused it, and the snapshot has the old data.
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func dataPool(t *testing.T, lab *harness.Lab, filesystem string) string {
	t.Helper()
	for _, fs := range harness.Decode[[]struct {
		Name  string   `json:"name"`
		Pools []string `json:"data_pools"`
	}](t, lab.Exec("ceph", "fs", "ls", "--format", "json")) {
		if fs.Name == filesystem && len(fs.Pools) == 1 {
			return fs.Pools[0]
		}
	}
	t.Fatalf("filesystem %s has no single data pool", filesystem)
	return ""
}
