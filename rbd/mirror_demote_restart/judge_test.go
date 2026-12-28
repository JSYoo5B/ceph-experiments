package mirror_demote_restart_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const demotionObjectBytes = 256 << 10

// The saved cursor alone does not prove the interruption caught a copy.
// The prefix must have arrived and the object at the cursor must still be old.
func interruptedCheckpoint(checkpoint uint64, atKill, before, after []byte) bool {
	if checkpoint == 0 || len(atKill) != len(before) || len(before) != len(after) || checkpoint >= uint64(len(before)/demotionObjectBytes) {
		return false
	}
	start := int(checkpoint) * demotionObjectBytes
	end := start + demotionObjectBytes
	return bytes.Equal(atKill[:start], after[:start]) && bytes.Equal(atKill[start:end], before[start:end]) && !bytes.Equal(before[start:end], after[start:end])
}

// rbdMirrorSnapshot binds a receiver copy to a local snapshot and the source
// mirror snapshot it is copying.
type rbdMirrorSnapshot struct {
	ID        uint64 `json:"id"`
	Name      string `json:"name"`
	Namespace struct {
		Type              string `json:"type"`
		State             string `json:"state"`
		Complete          *bool  `json:"complete"`
		PrimaryMirrorUUID string `json:"primary_mirror_uuid"`
		PrimarySnapID     uint64 `json:"primary_snap_id"`
		LastCopiedObject  uint64 `json:"last_copied_object_number"`
	} `json:"namespace"`
}

func decodeDemotionListing(data []byte) ([]rbdMirrorSnapshot, error) {
	var snaps []rbdMirrorSnapshot
	if err := json.Unmarshal(data, &snaps); err != nil {
		return nil, fmt.Errorf("decode snapshot listing: %w", err)
	}
	if snaps == nil {
		return nil, errors.New("snapshot listing is null")
	}
	return snaps, nil
}

// rbdIncompleteDemotion reports whether the newest snapshot of a
// non-primary image is the copy of the primary's demotion snapshot that the
// receiver has created but not completed.
func rbdIncompleteDemotion(snaps []rbdMirrorSnapshot) bool {
	if len(snaps) == 0 {
		return false
	}
	last := snaps[len(snaps)-1].Namespace
	return last.Type == "mirror" && last.State == "demoted" && last.PrimaryMirrorUUID != "" && last.Complete != nil && !*last.Complete
}

func demotionComplete(snaps []rbdMirrorSnapshot, original rbdMirrorSnapshot) (bool, error) {
	for _, snap := range snaps {
		if snap.ID != original.ID {
			continue
		}
		ns, want := snap.Namespace, original.Namespace
		if snap.Name != original.Name || ns.Type != "mirror" || ns.State != "demoted" ||
			ns.PrimaryMirrorUUID != want.PrimaryMirrorUUID || ns.PrimarySnapID != want.PrimarySnapID {
			return false, fmt.Errorf("demotion copy %d changed identity: %+v", snap.ID, snap)
		}
		if ns.Complete == nil {
			return false, fmt.Errorf("demotion copy %d has no completion field", snap.ID)
		}
		return *ns.Complete, nil
	}
	return false, fmt.Errorf("demotion copy %d is gone", original.ID)
}

func demotedReplicaAbsent(data []byte, name string) (bool, error) {
	var names []string
	if err := json.Unmarshal(data, &names); err != nil {
		return false, fmt.Errorf("decode image listing: %w", err)
	}
	if names == nil || slices.Contains(names, "") {
		return false, errors.New("image listing has null or empty evidence")
	}
	return !slices.Contains(names, name), nil
}

var errDemotionWindow = errors.New("demotion observation window elapsed")

// observeDemotionState waits for a condition, or confirms its current state
// with a fresh bounded read once the full local window has elapsed. Only a
// successful probe can supply ready=false as evidence of non-progress.
func observeDemotionState[T any](ctx context.Context, bound, probeBound, interval time.Duration, probe func(context.Context) (T, bool, error)) (T, bool, error) {
	read := func(probeCtx context.Context) (T, bool, error) {
		value, ready, err := probe(probeCtx)
		if ctxErr := probeCtx.Err(); ctxErr != nil {
			return value, false, errors.Join(ctxErr, err)
		}
		return value, ready, err
	}
	window, cancel := context.WithTimeoutCause(ctx, bound, errDemotionWindow)
	defer cancel()
	result, err := harness.Poll(window, bound+probeBound, probeBound, interval, read)
	if ctx.Err() != nil {
		return result.Value, false, ctx.Err()
	}
	if err == nil {
		return result.Value, true, nil
	}
	if !errors.Is(context.Cause(window), errDemotionWindow) || !errors.Is(err, context.DeadlineExceeded) {
		return result.Value, false, err
	}

	// The parent's deadline still applies. If the last in-window probe hit
	// the deadline, its response cannot stand in for a fresh observation.
	finalCtx, cancelFinal := context.WithTimeout(ctx, probeBound)
	defer cancelFinal()
	value, ready, err := read(finalCtx)
	if err != nil {
		return value, false, fmt.Errorf("confirm the state after %s: %w", bound, err)
	}
	return value, ready, nil
}

// judgeDemotion decides demotion-resume: completed means that the interrupted
// copy completed after the restart, gone that the replica of the removed
// primary was removed.
func judgeDemotion(completed, gone bool) ([]string, error) {
	var symptoms []string
	if !completed {
		symptoms = append(symptoms, "the interrupted demotion copy remains incomplete")
	}
	if !gone {
		symptoms = append(symptoms, "the replica of the removed primary is still listed")
	}
	return symptoms, nil
}

// judgeDemotionBytes decides resumed-bytes from the completed copy of an image
// whose receiver was stopped at checkpoint.
func judgeDemotionBytes(checkpoint uint64, data, before, after []byte) ([]string, error) {
	if len(data) != len(after) || len(before) != len(after) || len(data)%demotionObjectBytes != 0 || checkpoint == 0 || checkpoint >= uint64(len(data)/demotionObjectBytes) {
		return nil, fmt.Errorf("invalid resumed export or checkpoint %d", checkpoint)
	}
	if bytes.Equal(data, after) {
		return nil, nil
	}
	start := int(checkpoint) * demotionObjectBytes
	end := start + demotionObjectBytes
	if !bytes.Equal(data[:start], after[:start]) || !bytes.Equal(data[start:end], before[start:end]) || !bytes.Equal(data[end:], after[end:]) {
		return nil, fmt.Errorf("unexpected mismatch outside the skipped-object pattern at %d", checkpoint)
	}
	return []string{fmt.Sprintf("object %d at the checkpoint kept its previous bytes", checkpoint)}, nil
}
