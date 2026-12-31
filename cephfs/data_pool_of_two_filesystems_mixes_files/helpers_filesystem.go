package data_pool_of_two_filesystems_mixes_files

import (
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

// startMDS starts an MDS for the filesystem $0.
const startMDS = `
mkdir -p "/var/lib/ceph/mds/ceph-$0" /var/run/ceph
ceph auth get-or-create "mds.$0" mon 'allow profile mds' mgr 'allow profile mds' osd 'allow rw tag cephfs *=*' mds allow -o "/var/lib/ceph/mds/ceph-$0/keyring"
exec ceph-mds -f -i "$0" --mds-join-fs "$0" --mds-cache-memory-limit 134217728
`

// startFilesystem creates a filesystem with two pools and an MDS of its own and returns its
// data pool. There is no standby MDS, so none can go to the wrong filesystem.
func startFilesystem(lab *harness.Lab, name string) string {
	lab.T.Helper()
	metadata, data := name+"-metadata", name+"-data"
	lab.Exec("ceph", "osd", "pool", "create", metadata, "8")
	lab.Exec("ceph", "osd", "pool", "create", data, "8")
	lab.Exec("ceph", "fs", "new", name, metadata, data)
	mds, err := testcontainers.Run(lab.Ctx, lab.Image, lab.Cluster.WithClient(),
		testcontainers.WithEntrypoint("sh", "-ec"), testcontainers.WithCmd(startMDS, name))
	if mds != nil {
		testcontainers.CleanupContainer(lab.T, mds)
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Minute); !isActive(lab, name); time.Sleep(time.Second) {
		if time.Now().After(deadline) {
			lab.T.Fatalf("condition not established: %s has no active MDS: %s", name, lab.Exec("ceph", "fs", "status"))
		}
	}
	return data
}

func isActive(lab *harness.Lab, filesystem string) bool {
	lab.T.Helper()
	daemons := harness.Decode[struct {
		Map struct {
			Info map[string]struct {
				State string `json:"state"`
			} `json:"info"`
		} `json:"mdsmap"`
	}](lab.T, lab.Exec("ceph", "fs", "get", filesystem, "--format", "json")).Map.Info
	for _, daemon := range daemons {
		if daemon.State == "up:active" {
			return true
		}
	}
	return false
}
