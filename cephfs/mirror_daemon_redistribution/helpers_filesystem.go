package mirror_daemon_redistribution

import (
	"context"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs"
	"github.com/testcontainers/testcontainers-go"
)

type filesystem struct {
	Name, MetadataPool string
	ID                 int
}

// startFilesystem starts the one filesystem of a cluster with one MDS and waits until it is
// active.
func startFilesystem(lab *harness.Lab, site harness.Site, pacific bool) filesystem {
	lab.T.Helper()
	var fs filesystem
	if pacific {
		fs = startPacificFilesystem(lab, site)
	} else {
		started, err := cephfs.Start(lab.Ctx, site.Cluster, cephfs.Config{})
		if err != nil {
			lab.T.Fatal(err)
		}
		fs.Name, fs.MetadataPool = started.FilesystemName, started.MetadataPool
	}
	ctx, stop := context.WithTimeout(lab.Ctx, 2*time.Minute)
	defer stop()
	observer, err := ceph.Observe(site.Cluster)
	if err != nil {
		lab.T.Fatal(err)
	}
	if err := observer.WaitForClean(ctx); err != nil {
		lab.T.Fatal(err)
	}
	for {
		data, err := site.Cluster.Ceph(ctx, "fs", "get", fs.Name, "--format", "json")
		if err != nil {
			lab.T.Fatal(err)
		}
		got := harness.Decode[struct {
			ID     int `json:"id"`
			MDSMap struct {
				Info map[string]struct {
					State string `json:"state"`
				} `json:"info"`
			} `json:"mdsmap"`
		}](lab.T, string(data))
		if got.ID <= 0 {
			lab.T.Fatalf("filesystem %s has the ID %d", fs.Name, got.ID)
		}
		for _, mds := range got.MDSMap.Info {
			if mds.State == "up:active" {
				fs.ID = got.ID
				return fs
			}
		}
		sleep(lab, ctx)
	}
}

// startPacificFilesystem starts the MDS without the library, because Pacific lacks the
// setting refuse_standby_for_another_fs. The cluster has only one filesystem and one MDS, so
// it does not need the setting.
func startPacificFilesystem(lab *harness.Lab, site harness.Site) filesystem {
	lab.T.Helper()
	fs := filesystem{Name: "tc-cephfs", MetadataPool: "metadata"}
	for _, pool := range []string{fs.MetadataPool, "data"} {
		if _, err := site.Cluster.CreatePool(lab.Ctx, ceph.PoolConfig{Name: pool}); err != nil {
			lab.T.Fatal(err)
		}
	}
	if _, err := site.Cluster.Ceph(lab.Ctx, "fs", "new", fs.Name, fs.MetadataPool, "data"); err != nil {
		lab.T.Fatal(err)
	}
	mds, err := testcontainers.Run(lab.Ctx, lab.Image, site.Cluster.WithClient(), testcontainers.WithEntrypoint("sh", "-ec"), testcontainers.WithCmd(`
mkdir -p /var/lib/ceph/mds/ceph-a /var/run/ceph
ceph auth get-or-create mds.a mon 'allow profile mds' mgr 'allow profile mds' osd 'allow rw tag cephfs *=*' mds allow -o /var/lib/ceph/mds/ceph-a/keyring
exec ceph-mds -f -i a --mds-join-fs tc-cephfs --mds-cache-memory-limit 134217728`))
	if mds != nil {
		testcontainers.CleanupContainer(lab.T, mds)
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	return fs
}

// sleep waits a second before the next probe.
func sleep(lab *harness.Lab, ctx context.Context) {
	lab.T.Helper()
	select {
	case <-ctx.Done():
		lab.T.Fatal(ctx.Err())
	case <-time.After(time.Second):
	}
}
