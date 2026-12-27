package rbd_mirror_demote_restart_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/testcontainers/testcontainers-go"
)

const rbdDemoteRestartImageSize = 16 << 20

func rbdMirrorSnapshots(ctx context.Context, client testcontainers.Container, image string) ([]rbdMirrorSnapshot, string, error) {
	code, out, err := harness.RBDMultiClusterExec(ctx, client, "rbd", "snap", "ls", "--all", "--format", "json", image)
	if err != nil || code != 0 {
		return nil, string(out), fmt.Errorf("snap ls %s: exit %d, %v: %s", image, code, err, out)
	}
	snaps, err := decodeDemotionListing(out)
	if err != nil {
		return nil, string(out), fmt.Errorf("snap ls %s: %w: %s", image, err, out)
	}
	return snaps, string(out), nil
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

func TestRBDMirrorDemotionResumesAfterReceiverRestart(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Minute)
	defer cancel()
	const pool = "tc-rbd-demote"
	const resumed, removed = pool + "/resumed", pool + "/removed"
	source, sourceClient := harness.RBDMirrorSite(t, ctx, image, pool)
	destination, destinationClient := harness.RBDMirrorSite(t, ctx, image, pool)
	forward := harness.RBDMirrorLink(t, ctx, source, destination, image, pool, "source", "destination")
	reverse := harness.RBDMirrorLink(t, ctx, destination, source, image, pool, "destination", "source")
	harness.RBDScenarioWaitTransmitPeer(t, ctx, forward.SourceRBD, pool, "destination")
	harness.RBDScenarioWaitTransmitPeer(t, ctx, reverse.SourceRBD, pool, "source")

	before := map[string][]byte{}
	for index, image := range []string{resumed, removed} {
		before[image] = harness.RBDMultiClusterPayload(rbdDemoteRestartImageSize, 51+index)
		if err := sourceClient.CopyToContainer(ctx, before[image], "/tmp/rbd-demote-seed", 0o600); err != nil {
			t.Fatal(err)
		}
		harness.ExecOutput(t, ctx, sourceClient, "rbd", "import", "/tmp/rbd-demote-seed", image, "--object-size", "256K", "--image-feature", "layering,exclusive-lock", "--no-progress")
		harness.ExecOutput(t, ctx, sourceClient, "rm", "-f", "/tmp/rbd-demote-seed")
		harness.RBDScenarioCommand(t, ctx, forward.SourceRBD, "mirror", "image", "enable", image, "snapshot")
	}
	for _, image := range []string{resumed, removed} {
		harness.RBDScenarioWaitBytes(t, ctx, destinationClient, image, before[image])
	}

	daemon := forward.Daemons()[0]
	lease := harness.LimitRBDCopy(t, ctx, source, daemon)
	after := map[string][]byte{}
	for index, image := range []string{resumed, removed} {
		after[image] = harness.RBDMultiClusterPayload(rbdDemoteRestartImageSize, 71+index)
		harness.RBDMultiClusterWriteRange(t, ctx, sourceClient, image, rbdDemoteRestartImageSize, 0, after[image])
		harness.ExecOutput(t, ctx, sourceClient, "rm", "-f", "/tmp/rbd-fixture-write.diff")
	}
	// No mirror snapshot follows the rewrite: the demotion snapshot alone
	// carries the new bytes.
	for _, image := range []string{resumed, removed} {
		harness.RBDScenarioCommand(t, ctx, forward.SourceRBD, "mirror", "image", "demote", image)
	}
	for _, image := range []string{resumed, removed} {
		harness.VerifyRBDBytes(t, ctx, sourceClient, image, after[image])
	}
	for _, image := range []string{resumed, removed} {
		observed, err := harness.Observe(ctx, 2*time.Minute, 20*time.Second, time.Second, func(probeCtx context.Context) (string, bool, error) {
			snaps, raw, err := rbdMirrorSnapshots(probeCtx, destinationClient, image)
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

	// An abrupt stop of the same receiver container, then the condition
	// again: the demotion copies are still incomplete.
	harness.KillRBDReceiver(t, ctx, daemon)
	demotion := map[string]rbdMirrorSnapshot{}
	for _, image := range []string{resumed, removed} {
		snaps, raw, err := rbdMirrorSnapshots(ctx, destinationClient, image)
		if err != nil || !rbdIncompleteDemotion(snaps) {
			t.Fatalf("after the stop %s holds no incomplete demotion copy: %s %v", image, raw, err)
		}
		demotion[image] = snaps[len(snaps)-1]
		t.Logf("after the stop %s holds demotion copy %d at %s", image, demotion[image].ID, raw)
	}
	checkpoint := demotion[resumed].Namespace.LastCopiedObject
	atKill, err := harness.RBDMirrorExport(ctx, destinationClient, resumed)
	if err != nil || len(atKill) != len(before[resumed]) {
		t.Fatalf("read interrupted demotion head: %d bytes, %v", len(atKill), err)
	}
	interrupted := interruptedCheckpoint(checkpoint, atKill, before[resumed], after[resumed])
	// The demoted primary of the second image is removed while the receiver
	// is down; force is needed because the source is no longer primary.
	harness.RBDScenarioCommand(t, ctx, forward.SourceRBD, "mirror", "image", "disable", "--force", removed)
	harness.ExecOutput(t, ctx, sourceClient, "rbd", "rm", "--no-progress", removed)
	if err := lease.Restore(ctx); err != nil {
		t.Fatal(err)
	}
	if err := daemon.Start(ctx); err != nil {
		t.Fatal(err)
	}

	// Each symptom observed by the then step, by defect; none means
	// NOT_REPRODUCED.
	var bytesSymptoms []string
	// demotion-resume: the same demotion snapshot completes, and the replica
	// of the removed primary is removed.
	completed, resumedCopy, err := observeDemotionState(ctx, 5*time.Minute, 20*time.Second, 2*time.Second, func(probeCtx context.Context) (string, bool, error) {
		snaps, raw, err := rbdMirrorSnapshots(probeCtx, destinationClient, resumed)
		if err != nil {
			return raw, false, err
		}
		complete, err := demotionComplete(snaps, demotion[resumed])
		return raw, complete, err
	})
	if err != nil {
		t.Fatalf("observe demotion copy %d of %s: %v; snapshots %s", demotion[resumed].ID, resumed, err, completed)
	}
	t.Logf("demotion copy after observation: %s", completed)

	images, gone, err := observeDemotionState(ctx, 5*time.Minute, 20*time.Second, 2*time.Second, func(probeCtx context.Context) (string, bool, error) {
		code, out, err := harness.RBDMultiClusterExec(probeCtx, destinationClient, "rbd", "ls", "--format", "json", pool)
		if err != nil || code != 0 {
			return string(out), false, fmt.Errorf("list destination images: exit %d, %v: %s", code, err, out)
		}
		absent, err := demotedReplicaAbsent(out, "removed")
		return string(out), absent, err
	})
	if err != nil {
		t.Fatalf("observe removal of %s: %v; images %s", removed, err, images)
	}
	state, err := daemon.State(ctx)
	if err != nil || !state.Running {
		t.Fatalf("receiver unavailable after restart: %v %v", state, err)
	}
	resumeSymptoms := judgeDemotion(resumedCopy, gone)
	defer func() {
		if t.Failed() {
			return
		}
		experiment.Report(t, "rbd_mirror_demote_restart/demotion-resume", image, resumeSymptoms)
		if resumedCopy && interrupted {
			experiment.Report(t, "rbd_mirror_demote_restart/resumed-bytes", image, bytesSymptoms)
		}
	}()
	if !resumedCopy {
		t.Logf("resumed-bytes not evaluated: demotion copy %d of %s did not complete", demotion[resumed].ID, resumed)
		return
	}

	if !interrupted {
		t.Logf("resumed-bytes not evaluated: no interrupted checkpoint object (last_copied_object_number=%d)", checkpoint)
		return
	}
	// resumed-bytes: the completed copy holds the demotion snapshot's bytes.
	data, _, err := observeDemotionState(ctx, 4*time.Minute, time.Minute, 2*time.Second, func(probeCtx context.Context) ([]byte, bool, error) {
		data, err := harness.RBDMirrorExport(probeCtx, destinationClient, resumed)
		return data, err == nil && bytes.Equal(data, after[resumed]), err
	})
	if err != nil {
		t.Fatal(err)
	}
	bytesSymptoms, err = judgeDemotionBytes(checkpoint, data, before[resumed], after[resumed])
	if err != nil {
		t.Fatal(err)
	}
	if len(resumeSymptoms)+len(bytesSymptoms) != 0 {
		t.Logf("promotion and reverse replay not run: a defect was reproduced")
		return
	}

	// Planned failover completes: non-forced promotion, then the new
	// primary's next write and checkpoint replicate back to the old source.
	harness.RBDMultiClusterPromote(t, ctx, destinationClient, resumed)
	harness.RBDMultiClusterAssertPrimary(t, ctx, destinationClient, resumed, true)
	harness.RBDMultiClusterAssertPrimary(t, ctx, sourceClient, resumed, false)
	final := bytes.Clone(after[resumed])
	patch := harness.RBDMultiClusterPayload(1<<20, 89)
	copy(final[2<<20:], patch)
	harness.RBDMultiClusterWriteRange(t, ctx, destinationClient, resumed, rbdDemoteRestartImageSize, 2<<20, patch)
	harness.RBDScenarioCommand(t, ctx, reverse.SourceRBD, "mirror", "image", "snapshot", resumed)
	harness.RBDScenarioWaitBytes(t, ctx, sourceClient, resumed, final)
	t.Logf("demotion copy %d of %s completed after a restart of receiver %s; %s removed with its demoted primary; promoted destination replicated back", demotion[resumed].ID, resumed, daemon.DaemonName, removed)
}
