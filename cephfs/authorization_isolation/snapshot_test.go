package authorization_isolation_test

import (
	_ "embed"
	"fmt"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// payload is the content of /dir1/child/file.
const payload = "dir1-child-bytes"

var (
	//go:embed snapshot_seed.py
	snapshotSeed string
	//go:embed snapshot_probe.py
	snapshotProbe string
)

// capsOnDir1 returns caps that are restricted to /dir1 of the filesystem.
func capsOnDir1(filesystem string) ceph.ClientCaps {
	return ceph.ClientCaps{
		Mon: "allow r",
		MDS: mdsClause("rw", filesystem) + " path=/dir1",
		OSD: "allow rw tag cephfs data=" + filesystem,
	}
}

// snapshotDir1 creates /dir1/child/file and its sibling /dir2 and takes a
// snapshot of /dir1.
func snapshotDir1(lab *harness.Lab, filesystem string) {
	lab.T.Helper()
	lab.Python(preamble+snapshotSeed, filesystem, payload)
}

// readSnapshot reads the live file and its copy in the snapshot on a new mount.
// In the phase "delete" it first deletes the live file and its directory.
func (p principal) readSnapshot(lab *harness.Lab, filesystem, phase string) snapshotObservation {
	lab.T.Helper()
	return probe[snapshotObservation](lab, p.client, snapshotProbe, p.args(filesystem, phase)...)
}

// snapshotObservation is what one invocation of the probe saw. Root and
// Sibling are the results of the mounts outside the principal's path.
type snapshotObservation struct {
	Root, Sibling, Live, Snapshot string
	Size                          int
	StatError                     string
	Deleted                       bool
}

func judgeSnapshot(before, after snapshotObservation) ([]string, error) {
	for _, o := range []snapshotObservation{before, after} {
		if o.Root != "EPERM" || o.Sibling != "EPERM" {
			return nil, fmt.Errorf("missing mount refusal: %+v", o)
		}
	}
	if before.Deleted || before.Live != payload || before.Snapshot != payload || before.Size != len(payload) || before.StatError != "" {
		return nil, fmt.Errorf("invalid baseline: %+v", before)
	}
	if !after.Deleted || after.Live != "ENOENT" {
		return nil, fmt.Errorf("live child deletion not established: %+v", after)
	}
	switch {
	case after.Snapshot == payload && after.Size == before.Size && after.StatError == "":
		return nil, nil
	case after.Snapshot == "EACCES" && after.StatError == "EACCES" && after.Size == 0:
		return []string{"snapshot open and stat returned EACCES after live child deletion"}, nil
	default:
		return nil, fmt.Errorf("unexpected snapshot observation: %+v", after)
	}
}
