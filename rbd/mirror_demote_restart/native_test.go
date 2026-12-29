package mirror_demote_restart_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	rbdmirror "github.com/JSYoo5B/ceph-testcontainers-go/rbd/mirror"
	"github.com/testcontainers/testcontainers-go"
)

const (
	demotePool = "tc-rbd-demote"
	// The receiver must resume the copy of the first image. The primary of the
	// second one is removed while the receiver is down.
	resumed, removed = demotePool + "/resumed", demotePool + "/removed"
	demoteImageSize  = 16 << 20
)

var demoteImages = []string{resumed, removed}

// TestRBDMirrorDemotionResumesAfterReceiverRestart reports whether a receiver
// that is killed while it copies a demotion snapshot never completes the copy
// after its restart, and whether a completed copy has stale bytes.
func TestRBDMirrorDemotionResumesAfterReceiverRestart(t *testing.T) {
	// Given two clusters that mirror two images. The destination has their
	// first bytes. The primaries then have new bytes, which no snapshot carries
	// yet, and the link to the receiver is slow.
	lab := harness.Start(t)
	c := newDemoteCase(t, lab)
	c.replicateImages(t)
	slowLink := c.limitCopy(t)
	c.rewriteImages(t)

	// When both primaries are demoted, the receiver is killed while it copies
	// the demotion snapshots, one of the primaries is removed, and the same
	// receiver starts again at full speed.
	c.demotePrimaries(t)
	c.waitIncompleteCopies(t)
	stopped := c.killReceiver(t)
	c.removePrimary(t, removed)
	c.restartReceiver(t, slowLink)

	// Then an affected receiver leaves the copy incomplete and the replica of
	// the removed primary listed. A completed copy has the new bytes, or the
	// previous ones in the object at which the receiver was stopped. After a
	// correct copy the failover works.
	got := c.observe(t, stopped)
	if got.exact {
		requireFailback(t, lab.Ctx, c.mirror, resumed, c.after[resumed])
	}
	if got.data != nil {
		lab.Defect("resumed-bytes").Report(judgeDemotionBytes(stopped.checkpoint, got.data, c.before[resumed], c.after[resumed]))
	}
	lab.Defect("demotion-resume").Report(judgeDemotion(got.completed, got.gone))
}

// demoteCase is the mirrored pair with the bytes of each image before and after
// the rewrite.
type demoteCase struct {
	lab           *harness.Lab
	mirror        harness.RBDMirrorPair
	receiver      *rbdmirror.Daemon
	before, after map[string][]byte
}

func newDemoteCase(t *testing.T, lab *harness.Lab) *demoteCase {
	t.Helper()
	return &demoteCase{lab: lab, mirror: lab.RBDMirror, receiver: lab.RBDMirror.Forward.Daemons()[0],
		before: map[string][]byte{}, after: map[string][]byte{}}
}

// replicateImages creates the primaries and waits until the destination has
// exactly their bytes.
func (c *demoteCase) replicateImages(t *testing.T) {
	t.Helper()
	for index, image := range demoteImages {
		c.before[image] = harness.RBDPayload(demoteImageSize, 51+index)
		c.lab.ExecIn(c.mirror.Source.Client, "rbd", "create", image, "--size", "16M", "--object-size", "256K", "--image-feature", "layering,exclusive-lock")
		harness.RBDWriteRange(t, c.lab.Ctx, c.mirror.Source.Client, image, demoteImageSize, 0, c.before[image])
		c.sourceRBD(t, "mirror", "image", "enable", image, "snapshot")
	}
	for _, image := range demoteImages {
		harness.RBDWaitBytes(t, c.lab.Ctx, c.mirror.Destination.Client, image, c.before[image])
	}
}

// limitCopy slows the path from the source OSD to the receiver down until the
// lease is restored.
func (c *demoteCase) limitCopy(t *testing.T) *fault.NetworkProfileLease {
	t.Helper()
	return limitCopy(t, c.lab.Ctx, c.mirror.Source.Cluster, c.receiver)
}

// rewriteImages replaces every object of the primaries. No mirror snapshot
// follows: the demotion snapshot alone carries the new bytes.
func (c *demoteCase) rewriteImages(t *testing.T) {
	t.Helper()
	source := c.mirror.Source.Client
	for index, image := range demoteImages {
		c.after[image] = harness.RBDPayload(demoteImageSize, 71+index)
		harness.RBDWriteRange(t, c.lab.Ctx, source, image, demoteImageSize, 0, c.after[image])
	}
}

func (c *demoteCase) demotePrimaries(t *testing.T) {
	t.Helper()
	for _, image := range demoteImages {
		c.sourceRBD(t, "mirror", "image", "demote", image)
	}
	for _, image := range demoteImages {
		requireBytes(t, c.lab.Ctx, c.mirror.Source.Client, image, c.after[image])
	}
}

// waitIncompleteCopies waits until the receiver has begun to copy the demotion
// snapshot of each image. A copy that is already complete fails the test.
func (c *demoteCase) waitIncompleteCopies(t *testing.T) {
	t.Helper()
	for _, image := range demoteImages {
		observed, err := harness.Poll(c.lab.Ctx, 2*time.Minute, 20*time.Second, time.Second, func(probeCtx context.Context) (string, bool, error) {
			snaps, raw, err := rbdMirrorSnapshots(probeCtx, c.mirror.Destination.Client, image)
			if err != nil {
				return raw, false, nil
			}
			if n := len(snaps); n > 0 && snaps[n-1].Namespace.State == "demoted" && snaps[n-1].Namespace.Complete != nil && *snaps[n-1].Namespace.Complete {
				return raw, false, fmt.Errorf("the demotion snapshot of %s completed under the limit", image)
			}
			return raw, rbdIncompleteDemotion(snaps), nil
		})
		if err != nil {
			t.Fatalf("incomplete demotion copy of %s: %v; last %s", image, err, observed.Value)
		}
		t.Logf("destination %s copies the demotion snapshot: %s", image, observed.Value)
	}
}

// stoppedCopy is the copy of the resumed image while the receiver is down.
type stoppedCopy struct {
	snapshot   rbdMirrorSnapshot
	checkpoint uint64
	// interrupted means that the object at the checkpoint was not copied yet.
	interrupted bool
}

// killReceiver stops the receiver abruptly and requires that both copies are
// still incomplete.
func (c *demoteCase) killReceiver(t *testing.T) stoppedCopy {
	t.Helper()
	killReceiver(t, c.lab.Ctx, c.receiver)
	demotion := map[string]rbdMirrorSnapshot{}
	for _, image := range demoteImages {
		snaps, raw, err := rbdMirrorSnapshots(c.lab.Ctx, c.mirror.Destination.Client, image)
		if err != nil || !rbdIncompleteDemotion(snaps) {
			t.Fatalf("after the stop %s holds no incomplete demotion copy: %s %v", image, raw, err)
		}
		demotion[image] = snaps[len(snaps)-1]
		t.Logf("after the stop %s holds demotion copy %d at %s", image, demotion[image].ID, raw)
	}
	atKill, err := harness.RBDExport(c.lab.Ctx, c.mirror.Destination.Client, resumed)
	if err != nil || len(atKill) != len(c.before[resumed]) {
		t.Fatalf("read interrupted demotion head: %d bytes, %v", len(atKill), err)
	}
	checkpoint := demotion[resumed].Namespace.LastCopiedObject
	return stoppedCopy{demotion[resumed], checkpoint, interruptedCheckpoint(checkpoint, atKill, c.before[resumed], c.after[resumed])}
}

// removePrimary removes a demoted image on the source, which needs force
// because the image is no longer primary.
func (c *demoteCase) removePrimary(t *testing.T, image string) {
	t.Helper()
	c.sourceRBD(t, "mirror", "image", "disable", "--force", image)
	c.lab.ExecIn(c.mirror.Source.Client, "rbd", "rm", "--no-progress", image)
}

// restartReceiver restores the link speed and starts the same container.
func (c *demoteCase) restartReceiver(t *testing.T, slowLink *fault.NetworkProfileLease) {
	t.Helper()
	if err := slowLink.Restore(c.lab.Ctx); err != nil {
		t.Fatal(err)
	}
	if err := c.receiver.Start(c.lab.Ctx); err != nil {
		t.Fatal(err)
	}
}

// demoteOutcome is what the restarted receiver did.
type demoteOutcome struct {
	completed, gone bool
	// data is the completed copy, nil if resumed-bytes cannot be decided.
	data []byte
	// exact means that everything completed with the new bytes.
	exact bool
}

// observe waits for the completion of the stopped copy, for the removal of the
// other replica and, if the receiver was stopped at a usable checkpoint, for
// the new bytes.
func (c *demoteCase) observe(t *testing.T, stopped stoppedCopy) demoteOutcome {
	t.Helper()
	got := demoteOutcome{completed: c.observeCompletion(t, stopped.snapshot), gone: c.observeRemoval(t)}
	state, err := c.receiver.State(c.lab.Ctx)
	if err != nil || !state.Running {
		t.Fatalf("receiver unavailable after restart: %v %v", state, err)
	}
	switch {
	case !got.completed:
		t.Logf("resumed-bytes not evaluated: demotion copy %d of %s did not complete", stopped.snapshot.ID, resumed)
	case !stopped.interrupted:
		t.Logf("resumed-bytes not evaluated: no interrupted checkpoint object (last_copied_object_number=%d)", stopped.checkpoint)
	default:
		got.data, got.exact = c.observeBytes(t)
		got.exact = got.exact && got.gone
		if !got.exact {
			t.Logf("promotion and reverse replay not run: a defect was reproduced")
		}
	}
	return got
}

// observeCompletion reports whether the same demotion copy completes.
func (c *demoteCase) observeCompletion(t *testing.T, stopped rbdMirrorSnapshot) bool {
	t.Helper()
	last, completed, err := observeDemotionState(c.lab.Ctx, 5*time.Minute, 20*time.Second, 2*time.Second, func(probeCtx context.Context) (string, bool, error) {
		snaps, raw, err := rbdMirrorSnapshots(probeCtx, c.mirror.Destination.Client, resumed)
		if err != nil {
			return raw, false, err
		}
		complete, err := demotionComplete(snaps, stopped)
		return raw, complete, err
	})
	if err != nil {
		t.Fatalf("observe demotion copy %d of %s: %v; snapshots %s", stopped.ID, resumed, err, last)
	}
	t.Logf("demotion copy after observation: %s", last)
	return completed
}

// observeRemoval reports whether the replica of the removed primary goes away.
func (c *demoteCase) observeRemoval(t *testing.T) bool {
	t.Helper()
	images, gone, err := observeDemotionState(c.lab.Ctx, 5*time.Minute, 20*time.Second, 2*time.Second, func(probeCtx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(probeCtx, c.mirror.Destination.Client, "rbd", "ls", "--format", "json", demotePool)
		if err != nil || code != 0 {
			return string(out), false, fmt.Errorf("list destination images: exit %d, %v: %s", code, err, out)
		}
		absent, err := demotedReplicaAbsent(out, "removed")
		return string(out), absent, err
	})
	if err != nil {
		t.Fatalf("observe removal of %s: %v; images %s", removed, err, images)
	}
	return gone
}

// observeBytes returns the bytes of the completed copy and whether they are
// those of the demotion snapshot.
func (c *demoteCase) observeBytes(t *testing.T) ([]byte, bool) {
	t.Helper()
	data, exact, err := observeDemotionState(c.lab.Ctx, 4*time.Minute, time.Minute, 2*time.Second, func(probeCtx context.Context) ([]byte, bool, error) {
		data, err := harness.RBDExport(probeCtx, c.mirror.Destination.Client, resumed)
		return data, err == nil && bytes.Equal(data, c.after[resumed]), err
	})
	if err != nil {
		t.Fatal(err)
	}
	return data, exact
}

// sourceRBD runs rbd on the source with the identity of the link.
func (c *demoteCase) sourceRBD(t *testing.T, args ...string) {
	t.Helper()
	if _, err := c.mirror.Forward.SourceRBD(c.lab.Ctx, args...); err != nil {
		t.Fatal(err)
	}
}

func rbdMirrorSnapshots(ctx context.Context, client testcontainers.Container, image string) ([]rbdMirrorSnapshot, string, error) {
	code, out, err := harness.ExecCombined(ctx, client, "rbd", "snap", "ls", "--all", "--format", "json", image)
	if err != nil || code != 0 {
		return nil, string(out), fmt.Errorf("snap ls %s: exit %d, %v: %s", image, code, err, out)
	}
	snaps, err := decodeDemotionListing(out)
	if err != nil {
		return nil, string(out), fmt.Errorf("snap ls %s: %w: %s", image, err, out)
	}
	return snaps, string(out), nil
}
