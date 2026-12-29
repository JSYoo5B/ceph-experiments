package mirror_resume_checkpoint_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	rbdmirror "github.com/JSYoo5B/ceph-testcontainers-go/rbd/mirror"
	"github.com/testcontainers/testcontainers-go"
)

const (
	checkpointPool = "tc-rbd-checkpoint"
	mirrored       = checkpointPool + "/resumed"
	// Each snapshot carries 64 objects through the rate limit.
	checkpointImageSize = 16 << 20
	// copyRate lets the receiver copy one object of 256 KiB in about a second
	// and an image in more than a minute, so that the kill meets an incomplete
	// copy.
	copyRate = 2 * fault.MegabitPerSecond
	// replicaTimeout bounds the wait for a snapshot to replicate.
	replicaTimeout = 4 * time.Minute
	// checkpointKillAt is the progress the destination must report before
	// the receiver is killed: far enough into the copy for a positive
	// checkpoint, far from its end.
	checkpointKillAt = 8
	// checkpointAttempts bounds the when step: an attempt whose kill missed
	// the copy of the checkpoint object is reported and repeated with a new
	// snapshot.
	checkpointAttempts = 3
)

// TestRBDMirrorResumedCopyRecopiesCheckpointObject reports whether a receiver
// that is killed during a mirror snapshot copy and started again skips the
// object at its saved checkpoint. The checkpoint counts the objects copied, but
// a restart passes it as the index of the last copied object and resumes one
// object later.
func TestRBDMirrorResumedCopyRecopiesCheckpointObject(t *testing.T) {
	// Given two clusters that mirror an image, which reads back exactly on the
	// destination.
	lab := harness.Start(t)
	c := newCheckpointCase(t, lab)
	c.replicateImage(t)

	// When the image is rewritten and snapshotted, the receiver is killed after
	// it saved a positive checkpoint whose object still has the previous bytes
	// on the destination, and the same receiver completes the copy after a
	// restart.
	resumed := c.interruptAndResumeCopy(t)

	// Then an affected receiver leaves the previous bytes in the object at the
	// checkpoint, and a fixed one has copied exactly the snapshot's bytes, after
	// which a planned failover works.
	if bytes.Equal(resumed.final, resumed.after) {
		t.Logf("RBD %s holds the resumed snapshot's bytes: sha256=%x", mirrored, sha256.Sum256(resumed.after))
		c.sourceRBD(t, "mirror", "image", "demote", mirrored)
		requireFailback(t, lab.Ctx, c.mirror, mirrored, resumed.after)
	}
	lab.Report(judgeResumedCopy(resumed.checkpoint, resumed.final, resumed.before, resumed.after))
}

// checkpointCase is the mirrored pair with the bytes that both sides have.
type checkpointCase struct {
	lab      *harness.Lab
	mirror   harness.RBDMirrorPair
	receiver *rbdmirror.Daemon
	synced   []byte
}

func newCheckpointCase(t *testing.T, lab *harness.Lab) *checkpointCase {
	t.Helper()
	return &checkpointCase{lab: lab, mirror: lab.RBDMirror, receiver: lab.RBDMirror.Forward.Daemons()[0]}
}

// replicateImage creates the primary and waits until the destination has
// exactly its bytes, at full speed.
func (c *checkpointCase) replicateImage(t *testing.T) {
	t.Helper()
	c.synced = harness.RBDPayload(checkpointImageSize, 51)
	c.lab.ExecIn(c.mirror.Source.Client, "rbd", "create", mirrored, "--size", "16M", "--object-size", "256K", "--image-feature", "layering,exclusive-lock")
	harness.RBDWriteRange(t, c.lab.Ctx, c.mirror.Source.Client, mirrored, checkpointImageSize, 0, c.synced)
	c.sourceRBD(t, "mirror", "image", "enable", mirrored, "snapshot")
	waitBytes(t, c.lab.Ctx, c.mirror.Destination.Client, mirrored, c.synced)
}

// resumedCopy is a copy that was completed after a restart: the checkpoint at
// the kill, the bytes of the previous and of the copied snapshot and the bytes
// that the destination has.
type resumedCopy struct {
	checkpoint           uint64
	before, after, final []byte
}

// interruptAndResumeCopy repeats the interruption until a kill met the copy of
// the checkpoint object. A missed window is not a result: its completed copy
// must read back exactly, and the next attempt starts from it.
func (c *checkpointCase) interruptAndResumeCopy(t *testing.T) resumedCopy {
	t.Helper()
	var missed []string
	for attempt := 1; attempt <= checkpointAttempts; attempt++ {
		got, missedWindow := c.attempt(t, attempt)
		if missedWindow == nil {
			t.Logf("attempt %d: the kill interrupted the copy of object %d, the checkpoint", attempt, got.checkpoint)
			return got
		}
		missed = append(missed, fmt.Sprintf("attempt %d: %v", attempt, missedWindow))
		t.Logf("attempt %d missed the kill window: %v", attempt, missedWindow)
		if !bytes.Equal(got.final, got.after) {
			classes, err := objectClasses(got.final, got.before, got.after)
			t.Fatalf("attempt %d missed the kill window and its resumed copy does not read back exactly: %v %s", attempt, err, classSummary(classes))
		}
		c.synced = got.after
	}
	t.Fatalf("no attempt interrupted the copy of the checkpoint object: %s", strings.Join(missed, "; "))
	return resumedCopy{}
}

// attempt rewrites and snapshots the primary behind a slow link, kills the
// receiver during the copy, restarts it at full speed and waits for the same
// copy to complete. The error says why the kill missed the window.
func (c *checkpointCase) attempt(t *testing.T, attempt int) (resumedCopy, error) {
	t.Helper()
	ctx, destination := c.lab.Ctx, c.mirror.Destination.Client
	got := resumedCopy{before: c.synced, after: harness.RBDPayload(checkpointImageSize, 70+attempt)}
	slowLink := c.limitCopy(t)
	primaryID := c.rewriteAndSnapshot(t, got.after)

	// The kill follows a persisted checkpoint of at least checkpointKillAt
	// objects whose object the destination has not received yet.
	window := checkpointAwaitWindow(t, ctx, destination, mirrored, primaryID, got.before, got.after)
	t.Logf("attempt %d: killing the receiver at %s", attempt, window)
	c.killReceiver(t)

	// With the receiver down, the persisted checkpoint and the destination's
	// objects are read without a race.
	snaps, raw, err := mirrorSnapshots(ctx, destination, mirrored)
	if err != nil {
		t.Fatal(err)
	}
	snap, ok := copyOf(snaps, primaryID)
	if !ok || snap.Namespace.Complete == nil || snap.complete() {
		t.Fatalf("attempt %d: after the kill the destination holds no incomplete copy of primary snapshot %d: %s", attempt, primaryID, raw)
	}
	got.checkpoint = snap.Namespace.LastCopiedObject
	missedWindow := checkKillWindow(got.checkpoint, checkpointRead(t, ctx, destination, mirrored), got.before, got.after)
	t.Logf("attempt %d: copy %d of primary snapshot %d at the kill: last_copied_object_number=%d; %s", attempt, snap.ID, primaryID, got.checkpoint, raw)

	if err := slowLink.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.receiver.Start(ctx); err != nil {
		t.Fatal(err)
	}
	checkpointWaitComplete(t, ctx, c.mirror.Forward, destination, mirrored, snap)
	got.final = checkpointRead(t, ctx, destination, mirrored)
	return got, missedWindow
}

// limitCopy limits the source OSD's traffic to the receiver to copyRate until
// the lease is restored. The netem helper runs in the disposable OSD's network
// namespace.
func (c *checkpointCase) limitCopy(t *testing.T) *fault.NetworkProfileLease {
	t.Helper()
	ctx, source := c.lab.Ctx, c.mirror.Source.Cluster
	facts, err := ceph.FactsOf(source)
	if err != nil {
		t.Fatal(err)
	}
	osds, err := source.OSDs(ctx)
	if err != nil || len(osds) != 1 || facts.UsesHostNetwork {
		t.Fatalf("expected one bridge OSD: %d OSDs, %v", len(osds), err)
	}
	inspect, err := c.receiver.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := inspect.NetworkSettings.Networks[facts.NetworkName]
	if endpoint == nil || !endpoint.IPAddress.IsValid() {
		t.Fatalf("daemon %s has no endpoint on %s", c.receiver.DaemonName, facts.NetworkName)
	}
	// Only the source OSD's packets to the forward receiver are limited; the
	// source client and the reverse receiver keep their full-speed paths.
	limit := fault.NetworkProfile{HelperImage: fault.NetemHelperImage, Plane: ceph.PublicNetworkPlane, Peer: endpoint.IPAddress, Rate: copyRate}
	lease, err := fault.ApplyNetworkProfile(ctx, source, osds[0].Container, limit)
	if lease != nil {
		t.Cleanup(func() {
			cleanup, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := lease.Restore(cleanup); err != nil {
				t.Error(err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	return lease
}

// killReceiver interrupts the copy without a graceful shutdown.
func (c *checkpointCase) killReceiver(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(c.lab.Ctx, 30*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "docker", "kill", "--signal=KILL", c.receiver.GetContainerID()).CombinedOutput(); err != nil {
		t.Fatalf("kill receiver: %v %s", err, output)
	}
	for {
		state, err := c.receiver.State(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !state.Running {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("killed container %s still running: %v", c.receiver.GetContainerID(), ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// rewriteAndSnapshot replaces every object of the primary, takes a mirror
// snapshot and returns its ID.
func (c *checkpointCase) rewriteAndSnapshot(t *testing.T, data []byte) uint64 {
	t.Helper()
	source := c.mirror.Source.Client
	harness.RBDWriteRange(t, c.lab.Ctx, source, mirrored, checkpointImageSize, 0, data)
	requireBytes(t, c.lab.Ctx, source, mirrored, data)
	c.sourceRBD(t, "mirror", "image", "snapshot", mirrored)
	return checkpointNewestPrimary(t, c.lab.Ctx, source, mirrored)
}

// sourceRBD runs rbd on the source with the identity of the link.
func (c *checkpointCase) sourceRBD(t *testing.T, args ...string) {
	t.Helper()
	if _, err := c.mirror.Forward.SourceRBD(c.lab.Ctx, args...); err != nil {
		t.Fatal(err)
	}
}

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

func mirrorSnapshots(ctx context.Context, client testcontainers.Container, image string) ([]mirrorSnapshot, string, error) {
	code, out, err := harness.ExecCombined(ctx, client, "rbd", "snap", "ls", "--all", "--format", "json", image)
	if err != nil || code != 0 {
		return nil, string(out), fmt.Errorf("snap ls %s: exit %d, %v: %s", image, code, err, out)
	}
	var snaps []mirrorSnapshot
	if err := json.Unmarshal(out, &snaps); err != nil {
		return nil, string(out), fmt.Errorf("snap ls %s: %w: %s", image, err, out)
	}
	return snaps, string(out), nil
}

// copyOf returns the destination's copy of primary snapshot primaryID.
func copyOf(snaps []mirrorSnapshot, primaryID uint64) (mirrorSnapshot, bool) {
	for _, snap := range snaps {
		if snap.Namespace.Type == "mirror" && snap.Namespace.State == "non-primary" && snap.Namespace.PrimaryMirrorUUID != "" && snap.Namespace.PrimarySnapID == primaryID {
			return snap, true
		}
	}
	return mirrorSnapshot{}, false
}

func checkpointNewestPrimary(t *testing.T, ctx context.Context, client testcontainers.Container, image string) uint64 {
	t.Helper()
	snaps, raw, err := mirrorSnapshots(ctx, client, image)
	if err != nil {
		t.Fatal(err)
	}
	for index := len(snaps) - 1; index >= 0; index-- {
		if snaps[index].Namespace.Type == "mirror" && snaps[index].Namespace.State == "primary" {
			return snaps[index].ID
		}
	}
	t.Fatalf("source %s has no primary mirror snapshot: %s", image, raw)
	return 0
}

// checkpointAwaitWindow waits until the destination's copy of primary
// snapshot primaryID persisted a checkpoint of at least checkpointKillAt
// while the destination still holds the old bytes of the object at the
// checkpoint, and describes what it saw. A checkpoint whose object already
// arrived lags the copy (the receiver skips a progress update while another
// is in flight), and the wait goes on. The read after the kill decides
// whether the window held.
func checkpointAwaitWindow(t *testing.T, parent context.Context, client testcontainers.Container, image string, primaryID uint64, before, after []byte) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	var lagging []uint64
	var last string
	for {
		select {
		case <-ctx.Done():
			t.Fatalf("no checkpoint of at least %d with its object still old in the copy of primary snapshot %d: %v; lagging checkpoints %v; last %s", checkpointKillAt, primaryID, ctx.Err(), lagging, last)
		case <-time.After(500 * time.Millisecond):
		}
		snaps, raw, err := mirrorSnapshots(ctx, client, image)
		if err != nil {
			last = err.Error()
			continue
		}
		snap, ok := copyOf(snaps, primaryID)
		if !ok {
			last = raw
			continue
		}
		if snap.complete() {
			t.Fatalf("copy %d of primary snapshot %d completed under the limit: %s", snap.ID, primaryID, raw)
		}
		checkpoint := snap.Namespace.LastCopiedObject
		last = fmt.Sprintf("last_copied_object_number=%d", checkpoint)
		if checkpoint < checkpointKillAt {
			continue
		}
		data, err := harness.RBDExport(ctx, client, image)
		if err != nil {
			last = err.Error()
			continue
		}
		if err := checkKillWindow(checkpoint, data, before, after); err != nil {
			if !slices.Contains(lagging, checkpoint) {
				lagging = append(lagging, checkpoint)
			}
			last = err.Error()
			continue
		}
		return fmt.Sprintf("checkpoint %d with object %d old before the kill (lagging checkpoints passed over: %v)", checkpoint, checkpoint, lagging)
	}
}

func checkpointWaitComplete(t *testing.T, ctx context.Context, link *rbdmirror.Container, client testcontainers.Container, image string, interrupted mirrorSnapshot) {
	t.Helper()
	observed, err := harness.Poll(ctx, 5*time.Minute, 20*time.Second, 2*time.Second, func(probeCtx context.Context) (string, bool, error) {
		snaps, raw, err := mirrorSnapshots(probeCtx, client, image)
		if err != nil {
			return raw, false, nil
		}
		for _, snap := range snaps {
			if snap.ID == interrupted.ID {
				if snap.Namespace.Type != "mirror" || snap.Namespace.State != "non-primary" || snap.Namespace.PrimaryMirrorUUID != interrupted.Namespace.PrimaryMirrorUUID || snap.Namespace.PrimarySnapID != interrupted.Namespace.PrimarySnapID {
					return raw, false, fmt.Errorf("copy %d changed identity at primary snapshot %d", snap.ID, snap.Namespace.PrimarySnapID)
				}
				return raw, snap.complete(), nil
			}
		}
		return raw, false, fmt.Errorf("copy %d is gone", interrupted.ID)
	})
	if err != nil {
		name := image[strings.LastIndex(image, "/")+1:]
		status, statusErr := link.ImageStatus(ctx, name)
		t.Fatalf("the restarted receiver did not complete copy %d of %s: %v; snapshots %s; status %+v %v", interrupted.ID, image, err, observed.Value, status, statusErr)
	}
	t.Logf("copy %d of %s completed after the restart: %s", interrupted.ID, image, observed.Value)
}

func checkpointRead(t *testing.T, ctx context.Context, client testcontainers.Container, image string) []byte {
	t.Helper()
	var read []byte
	observed, err := harness.Poll(ctx, 2*time.Minute, time.Minute, 2*time.Second, func(probeCtx context.Context) (string, bool, error) {
		data, err := harness.RBDExport(probeCtx, client, image)
		if err != nil {
			return err.Error(), false, nil
		}
		read = data
		return "", true, nil
	})
	if err != nil {
		t.Fatalf("export %s: %v; last %s", image, err, observed.Value)
	}
	return read
}

func requireBytes(t *testing.T, ctx context.Context, client testcontainers.Container, image string, want []byte) {
	t.Helper()
	data, err := harness.RBDExport(ctx, client, image)
	if err != nil || !bytes.Equal(data, want) {
		t.Fatalf("verify %s: %d bytes, expected %d matching bytes, error %v", image, len(data), len(want), err)
	}
}

// waitBytes waits until image has exactly the content want.
func waitBytes(t *testing.T, ctx context.Context, client testcontainers.Container, image string, want []byte) {
	t.Helper()
	observed, err := harness.Poll(ctx, replicaTimeout, time.Minute, 2*time.Second, func(probe context.Context) (string, bool, error) {
		data, err := harness.RBDExport(probe, client, image)
		return fmt.Sprintf("%d bytes, %v", len(data), err), err == nil && bytes.Equal(data, want), nil
	})
	if err != nil {
		t.Fatalf("wait for exact replica of %s: %v, last %s", image, err, observed.Value)
	}
}
