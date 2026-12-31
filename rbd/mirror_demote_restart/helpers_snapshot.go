package mirror_demote_restart

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

// mirrorSnapshot is a snapshot on the destination. PrimaryMirrorUUID and PrimarySnapID name
// the snapshot on the source that it is a copy of.
type mirrorSnapshot struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Namespace struct {
		Type              string `json:"type"`
		State             string `json:"state"`
		Complete          *bool  `json:"complete"`
		PrimaryMirrorUUID string `json:"primary_mirror_uuid"`
		PrimarySnapID     uint64 `json:"primary_snap_id"`
	} `json:"namespace"`
}

// waitForIncompleteCopy waits until the receiver has begun to copy the demotion snapshot. A
// copy that is already complete fails the test.
func waitForIncompleteCopy(lab *harness.Lab, image string) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 20*time.Second, time.Second, func(ctx context.Context) (string, bool, error) {
		snapshots, raw, err := listSnapshots(ctx, lab.RBDMirror.Destination.Client, image)
		if err != nil {
			return raw, false, nil
		}
		if n := len(snapshots); n > 0 {
			if s := snapshots[n-1].Namespace; s.State == "demoted" && s.Complete != nil && *s.Complete {
				return raw, false, errors.New("the copy is already complete")
			}
		}
		_, incomplete := incompleteDemotion(snapshots)
		return raw, incomplete, nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: no incomplete copy of the demotion snapshot of %s: %v, last %s", image, err, last.Value)
	}
}

// requireIncompleteCopy returns the incomplete copy of the demotion snapshot.
func requireIncompleteCopy(lab *harness.Lab, image string) mirrorSnapshot {
	lab.T.Helper()
	snapshots, raw, err := listSnapshots(lab.Ctx, lab.RBDMirror.Destination.Client, image)
	snapshot, incomplete := incompleteDemotion(snapshots)
	if err != nil || !incomplete {
		lab.T.Fatalf("condition not established: %s has no incomplete copy of the demotion snapshot after the kill: %v, %s", image, err, raw)
	}
	lab.T.Logf("%s after the kill: %s", image, raw)
	return snapshot
}

// incompleteDemotion returns the newest snapshot if it is the copy of a demotion snapshot
// that the receiver has not completed.
func incompleteDemotion(snapshots []mirrorSnapshot) (mirrorSnapshot, bool) {
	if len(snapshots) == 0 {
		return mirrorSnapshot{}, false
	}
	last := snapshots[len(snapshots)-1]
	n := last.Namespace
	return last, n.Type == "mirror" && n.State == "demoted" && n.PrimaryMirrorUUID != "" && n.Complete != nil && !*n.Complete
}

// copyCompleted tells whether the snapshot is complete now. It is an error if the snapshot
// is gone or has become the copy of another one.
func copyCompleted(snapshots []mirrorSnapshot, stopped mirrorSnapshot) (bool, error) {
	for _, s := range snapshots {
		if s.ID != stopped.ID {
			continue
		}
		n, want := s.Namespace, stopped.Namespace
		if s.Name != stopped.Name || n.Type != want.Type || n.State != want.State || n.PrimaryMirrorUUID != want.PrimaryMirrorUUID || n.PrimarySnapID != want.PrimarySnapID {
			return false, fmt.Errorf("the snapshot %d changed its identity: %+v", s.ID, s)
		}
		if n.Complete == nil {
			return false, fmt.Errorf("the snapshot %d has no completion field", s.ID)
		}
		return *n.Complete, nil
	}
	return false, fmt.Errorf("the snapshot %d is gone", stopped.ID)
}

// listSnapshots returns the snapshots of the image and the output of the command.
func listSnapshots(ctx context.Context, client testcontainers.Container, image string) ([]mirrorSnapshot, string, error) {
	code, out, err := harness.ExecCombined(ctx, client, "rbd", "snap", "ls", "--all", "--format", "json", image)
	if err != nil || code != 0 {
		return nil, string(out), fmt.Errorf("list the snapshots of %s: exit code %d, %v: %s", image, code, err, out)
	}
	snapshots, err := decodeSnapshots(out)
	return snapshots, string(out), err
}

func decodeSnapshots(data []byte) ([]mirrorSnapshot, error) {
	var snapshots []mirrorSnapshot
	if err := json.Unmarshal(data, &snapshots); err != nil {
		return nil, fmt.Errorf("decode the snapshot list: %w", err)
	}
	if snapshots == nil {
		return nil, errors.New("the snapshot list is null")
	}
	return snapshots, nil
}
