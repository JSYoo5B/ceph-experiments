package mirror_resume_checkpoint

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

// mirrorSnapshot is a snapshot of the image. On the destination, PrimaryMirrorUUID and
// PrimarySnapID name the snapshot on the source that it is a copy of, and LastCopiedObject is
// the checkpoint: the number of objects that the receiver has copied without a gap.
type mirrorSnapshot struct {
	ID        uint64 `json:"id"`
	Namespace struct {
		Type              string `json:"type"`
		State             string `json:"state"`
		Complete          *bool  `json:"complete"`
		PrimaryMirrorUUID string `json:"primary_mirror_uuid"`
		PrimarySnapID     uint64 `json:"primary_snap_id"`
		LastCopiedObject  uint64 `json:"last_copied_object_number"`
	} `json:"namespace"`
}

func (s mirrorSnapshot) complete() bool {
	return s.Namespace.Complete != nil && *s.Namespace.Complete
}

// listSnapshots returns the snapshots of the image and the output of the command.
func listSnapshots(ctx context.Context, client testcontainers.Container) ([]mirrorSnapshot, string, error) {
	code, out, err := harness.ExecCombined(ctx, client, "rbd", "snap", "ls", "--all", "--format", "json", image)
	if err != nil || code != 0 {
		return nil, string(out), fmt.Errorf("list the snapshots: exit code %d, %v: %s", code, err, out)
	}
	var snapshots []mirrorSnapshot
	if err := json.Unmarshal(out, &snapshots); err != nil {
		return nil, string(out), fmt.Errorf("list the snapshots: %w: %s", err, out)
	}
	return snapshots, string(out), nil
}

func newestPrimarySnapshot(lab *harness.Lab) uint64 {
	lab.T.Helper()
	snapshots, raw, err := listSnapshots(lab.Ctx, lab.RBDMirror.Source.Client)
	if err != nil {
		lab.T.Fatal(err)
	}
	for _, s := range slices.Backward(snapshots) {
		if s.Namespace.Type == "mirror" && s.Namespace.State == "primary" {
			return s.ID
		}
	}
	lab.T.Fatalf("the source has no mirror snapshot: %s", raw)
	return 0
}

// copyOf returns the copy of the snapshot of the source with this ID.
func copyOf(snapshots []mirrorSnapshot, primaryID uint64) (mirrorSnapshot, bool) {
	for _, s := range snapshots {
		if n := s.Namespace; n.Type == "mirror" && n.State == "non-primary" && n.PrimaryMirrorUUID != "" && n.PrimarySnapID == primaryID {
			return s, true
		}
	}
	return mirrorSnapshot{}, false
}

// waitForCheckpoint waits until the receiver has saved a checkpoint of at least minimum
// objects while the object at the checkpoint is still old. The checkpoint can lag behind the
// copy, because the receiver skips an update while another one is in flight. The wait then
// goes on. Only the read after the kill decides whether the object was old.
func waitForCheckpoint(lab *harness.Lab, primaryID, minimum uint64, old, latest []byte) {
	lab.T.Helper()
	destination := lab.RBDMirror.Destination.Client
	ctx, cancel := context.WithTimeout(lab.Ctx, 3*time.Minute)
	defer cancel()
	last := ""
	for {
		select {
		case <-ctx.Done():
			lab.T.Fatalf("condition not established: no checkpoint of at least %d objects with an old object: %v; last %s", minimum, ctx.Err(), last)
		case <-time.After(500 * time.Millisecond):
		}
		snapshots, raw, err := listSnapshots(ctx, destination)
		if err != nil {
			last = err.Error()
			continue
		}
		s, found := copyOf(snapshots, primaryID)
		if !found {
			last = raw
			continue
		}
		if s.complete() {
			lab.T.Fatalf("condition not established: the copy is complete in spite of the limit: %s", raw)
		}
		checkpoint := s.Namespace.LastCopiedObject
		last = fmt.Sprintf("checkpoint %d", checkpoint)
		if checkpoint < minimum {
			continue
		}
		data, err := exportImage(ctx, destination)
		if err != nil {
			last = err.Error()
			continue
		}
		atCheckpoint, err := compareObjects(data, old, latest)
		if err == nil {
			err = checkKill(checkpoint, atCheckpoint)
		}
		if err != nil {
			last = err.Error()
			continue
		}
		lab.T.Logf("the receiver has the checkpoint %d before the kill", checkpoint)
		return
	}
}

// checkKill returns why a kill at this checkpoint does not show where the receiver resumes.
// The checkpoint must be inside the image, all objects below it must be new, and the one at
// the checkpoint must be old, so that its copy was in flight or not started.
func checkKill(checkpoint uint64, atKill objects) error {
	switch {
	case checkpoint == 0:
		return fmt.Errorf("without a checkpoint the receiver begins with the first object: %s", atKill)
	case checkpoint >= uint64(len(atKill)):
		return fmt.Errorf("the checkpoint %d covers all objects: %s", checkpoint, atKill)
	case !atKill[:checkpoint].allNew():
		return fmt.Errorf("an object below the checkpoint %d is not new: %s", checkpoint, atKill)
	case atKill[checkpoint] != "old":
		return fmt.Errorf("the object at the checkpoint %d is not old: %s", checkpoint, atKill)
	}
	return nil
}

// requireIncompleteCopy returns the incomplete copy of the snapshot while the receiver is
// down.
func requireIncompleteCopy(lab *harness.Lab, primaryID uint64) mirrorSnapshot {
	lab.T.Helper()
	snapshots, raw, err := listSnapshots(lab.Ctx, lab.RBDMirror.Destination.Client)
	if err != nil {
		lab.T.Fatal(err)
	}
	s, found := copyOf(snapshots, primaryID)
	if !found || s.Namespace.Complete == nil || s.complete() {
		lab.T.Fatalf("condition not established: the destination has no incomplete copy after the kill: %s", raw)
	}
	lab.T.Logf("the snapshots after the kill: %s", raw)
	return s
}

// waitForCompleteCopy waits until the receiver has completed the same copy.
func waitForCompleteCopy(lab *harness.Lab, stopped mirrorSnapshot) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 5*time.Minute, 20*time.Second, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		snapshots, raw, err := listSnapshots(ctx, lab.RBDMirror.Destination.Client)
		if err != nil {
			return raw, false, nil
		}
		for _, s := range snapshots {
			if s.ID != stopped.ID {
				continue
			}
			n, want := s.Namespace, stopped.Namespace
			if n.Type != want.Type || n.State != want.State || n.PrimaryMirrorUUID != want.PrimaryMirrorUUID || n.PrimarySnapID != want.PrimarySnapID {
				return raw, false, fmt.Errorf("the snapshot %d changed its identity", s.ID)
			}
			return raw, s.complete(), nil
		}
		return raw, false, fmt.Errorf("the snapshot %d is gone", stopped.ID)
	})
	if err != nil {
		status, statusErr := lab.RBDMirror.Forward.ImageStatus(lab.Ctx, image[len(pool)+1:])
		lab.T.Fatalf("the receiver did not complete the copy after its restart: %v; snapshots %s; status %+v %v", err, last.Value, status, statusErr)
	}
	lab.T.Logf("the snapshots after the resumed copy: %s", last.Value)
}
