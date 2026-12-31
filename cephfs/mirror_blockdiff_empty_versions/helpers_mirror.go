package mirror_blockdiff_empty_versions

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	cephfsmirror "github.com/JSYoo5B/ceph-testcontainers-go/cephfs/mirror"
)

// blockdiffThreshold is the file size up to which the mirror daemon copies a changed file
// whole instead of asking for its changed blocks. Its default is far above the files here.
const blockdiffThreshold = "cephfs_mirror_blockdiff_min_file_size"

// askForBlocksOfSmallFiles makes the mirror daemon ask for the changed blocks of a file of
// any size. A release without the setting always asks.
func (s site) askForBlocksOfSmallFiles() {
	s.lab.T.Helper()
	switch _, err := s.Cluster.Ceph(s.lab.Ctx, "config", "help", blockdiffThreshold); {
	case err == nil:
		if _, err := s.Cluster.Ceph(s.lab.Ctx, "config", "set", "client", blockdiffThreshold, "0"); err != nil {
			s.lab.T.Fatal(err)
		}
		s.lab.T.Logf("%s set to 0 for the mirror daemon", blockdiffThreshold)
	case errors.Is(err, fs.ErrNotExist):
		s.lab.T.Logf("the image has no %s", blockdiffThreshold)
	default:
		s.lab.T.Fatal(err)
	}
}

// mirror is a CephFS mirror of the directory with one daemon.
type mirror struct {
	*cephfsmirror.Container
	daemon              *cephfsmirror.Daemon
	source, destination site
	lab                 *harness.Lab
}

// startMirror starts the mirror and removes it before the clusters.
func startMirror(lab *harness.Lab, source, destination site) mirror {
	lab.T.Helper()
	container, err := cephfsmirror.Run(lab.Ctx, lab.Image, cephfsmirror.WithConfig(cephfsmirror.Config{
		Source: source.Cluster, Destination: destination.Cluster,
		SourceFilesystem: source.FS.FilesystemName, DestinationFilesystem: destination.FS.FilesystemName,
		Directories: []string{directory},
	}))
	if container != nil {
		lab.T.Cleanup(func() {
			harness.ReleaseAfterDiagnostics(lab.T, 2*time.Minute, func(ctx context.Context) {
				for _, daemon := range container.Daemons() {
					harness.LogContainer(lab.T, ctx, "cephfs-mirror", daemon.Container)
				}
				harness.LogContainer(lab.T, ctx, "source MDS", source.mds().Container)
			}, func(ctx context.Context) {
				if err := container.Terminate(ctx); err != nil {
					lab.T.Errorf("terminate the CephFS mirror: %v", err)
				}
			})
		})
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	if n := len(container.Daemons()); n != 1 {
		lab.T.Fatalf("the mirror has %d daemons, want one", n)
	}
	return mirror{Container: container, daemon: container.Daemons()[0], source: source, destination: destination, lab: lab}
}

func (m mirror) stop() {
	m.lab.T.Helper()
	timeout := 10 * time.Second
	if err := m.daemon.Stop(m.lab.Ctx, &timeout); err != nil {
		m.lab.T.Fatal(err)
	}
}

func (m mirror) start() {
	m.lab.T.Helper()
	if err := m.daemon.Start(m.lab.Ctx); err != nil {
		m.lab.T.Fatal(err)
	}
}

// requireArrived waits until the mirror reports the snapshot of the source as synchronized,
// and requires the same files in it on the destination.
func (m mirror) requireArrived(s snapshot) {
	m.lab.T.Helper()
	if status, err := m.WaitSnapshotSynced(m.lab.Ctx, directory, cephfsmirror.Snapshot{ID: s.ID, Name: s.Name}); err != nil {
		m.lab.T.Fatalf("condition not established: %s was not synchronized: %v: %+v", s.Name, err, status)
	}
	if !m.destination.has(s) {
		m.lab.T.Fatalf("condition not established: the destination does not have the files of %+v", s)
	}
}

// waitSyncedOrMDSStopped waits until the mirror reports the snapshot as the last one that it
// has synchronized, the MDS container of the source stops or four minutes pass. It tells
// whether the mirror has reported the snapshot.
func (m mirror) waitSyncedOrMDSStopped(s snapshot) bool {
	m.lab.T.Helper()
	last := "none"
	defer func() { m.lab.T.Logf("last status of the mirror: %s", last) }()
	for deadline := time.Now().Add(4 * time.Minute); time.Now().Before(deadline); time.Sleep(2 * time.Second) {
		state, err := m.source.mds().State(m.lab.Ctx)
		if err != nil {
			m.lab.T.Fatal(err)
		}
		if !state.Running {
			return false
		}
		ctx, cancel := context.WithTimeout(m.lab.Ctx, 20*time.Second)
		status, err := m.DirectoryStatus(ctx, directory)
		cancel()
		last = fmt.Sprintf("state %q, current %s, last synchronized %s, error %v", status.State, describe(status.CurrentSnapshot), describe(status.LastSyncedSnapshot), err)
		if synced := status.LastSyncedSnapshot; synced != nil && synced.ID == s.ID && synced.Name == s.Name {
			return true
		}
	}
	return false
}

func describe(s *cephfsmirror.Snapshot) string {
	if s == nil {
		return "none"
	}
	return fmt.Sprintf("%s(%d)", s.Name, s.ID)
}
