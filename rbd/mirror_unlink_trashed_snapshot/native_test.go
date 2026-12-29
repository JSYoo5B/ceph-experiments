package mirror_unlink_trashed_snapshot_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	rbdmirror "github.com/JSYoo5B/ceph-testcontainers-go/rbd/mirror"
	"github.com/testcontainers/testcontainers-go"
)

const (
	unlinkPool      = "tc-rbd-unlink"
	unlinkImageName = "primary"
	unlinkImage     = unlinkPool + "/" + unlinkImageName
	unlinkClone     = unlinkPool + "/holder"
	unlinkImageSize = 4 << 20
	// replicaTimeout bounds the wait for a snapshot to replicate.
	replicaTimeout = 4 * time.Minute
)

// TestRBDMirrorUnlinkFromTrashedSnapshot reports whether the receiver of a
// snapshot mirror fails when it unlinks itself from a mirror snapshot of the
// primary that is in the trash namespace.
func TestRBDMirrorUnlinkFromTrashedSnapshot(t *testing.T) {
	// Given a mirrored image whose snapshot S1 the receiver has copied and
	// starts its next sync from, and S1 removed while a clone holds it, which
	// keeps it in the trash.
	lab := harness.Start(t)
	c := newUnlinkCase(t, lab)
	c.replicateImage(t)
	s1 := c.syncSnapshot(t)
	c.moveToTrash(t, s1)

	// When the receiver has copied the next mirror snapshot and unlinks itself
	// from S1.
	c.writeAndSnapshot(t, 13)
	c.waitUnlink(t, s1)

	// Then the unlink of an affected receiver refuses S1 and stops the replay
	// with EINVAL, and that of a fixed one skips S1. S1 is still in the trash,
	// and a later write replicates, on an affected version after the replayer
	// was started again.
	c.requireTrashed(t, s1)
	c.requireLaterWrite(t)
	lab.Report(judgeUnlink(s1.ID, c.finalLog(t)))
}

// unlinkCase is the mirrored pair with the receiver and its peer entry on the
// source.
type unlinkCase struct {
	lab      *harness.Lab
	mirror   harness.RBDMirrorPair
	receiver *rbdmirror.Daemon
	peer     string
}

// newUnlinkCase sets the log levels that the judgement needs. The receiver is
// already running and gets them from the monitors. It must have them before S1
// is unlinked, or the log lacks the lines and the test fails.
//
// The receiver names the snapshot it unlinks from, and the unlink request of
// the remote image, which runs in the receiver on its connection to the source
// as the bootstrap peer client, names the snapshot and its state.
func newUnlinkCase(t *testing.T, lab *harness.Lab) *unlinkCase {
	t.Helper()
	mirror := lab.RBDMirror
	lab.ExecIn(mirror.Destination.Client, "ceph", "config", "set", "client", "debug_rbd_mirror", "10")
	lab.ExecIn(mirror.Source.Client, "ceph", "config", "set", "client.rbd-mirror-peer", "debug_rbd", "15")
	return &unlinkCase{lab: lab, mirror: mirror, receiver: mirror.Forward.Daemons()[0],
		peer: unlinkSourcePeer(t, lab.Ctx, mirror.Forward)}
}

// replicateImage is the control that an ordinary write and mirror snapshot
// replicate.
func (c *unlinkCase) replicateImage(t *testing.T) {
	t.Helper()
	c.lab.ExecIn(c.mirror.Source.Client, "rbd", "create", unlinkImage, "--size", strconv.Itoa(unlinkImageSize>>20)+"M", "--image-feature", "layering,exclusive-lock")
	first := c.write(t, 11)
	c.sourceRBD(t, "mirror", "image", "enable", unlinkImage, "snapshot")
	c.waitReplica(t, first)
}

// syncSnapshot takes the next mirror snapshot and waits until the receiver has
// copied it. The receiver keeps its peer linked to the snapshot as the start of
// the next sync.
func (c *unlinkCase) syncSnapshot(t *testing.T) unlinkSnapshot {
	t.Helper()
	ctx, source := c.lab.Ctx, c.mirror.Source.Client
	second := c.write(t, 12)
	before := unlinkListing(t, ctx, source, unlinkImage)
	c.snapshot(t)
	s1 := unlinkNewMirrorSnapshot(t, ctx, source, before)
	t.Logf("S1 is primary mirror snapshot %d %s", s1.ID, s1.Name)
	c.waitReplica(t, second)
	synced, err := harness.Poll(ctx, 2*time.Minute, 20*time.Second, 2*time.Second, func(probeCtx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(probeCtx, c.mirror.Destination.Client, "rbd", "snap", "ls", "--all", "--format", "json", unlinkImage)
		if err != nil || code != 0 {
			return string(out), false, nil
		}
		snaps, err := parseUnlinkSnapshots(out)
		if err != nil {
			return string(out), false, err
		}
		if len(snaps) == 0 {
			return string(out), false, nil
		}
		last := snaps[len(snaps)-1].Namespace
		return string(out), last.Type == "mirror" && last.State == "non-primary" && last.PrimarySnapID == s1.ID && last.Complete != nil && *last.Complete, nil
	})
	if err != nil {
		t.Fatalf("destination has no complete copy of S1 (%d) as its newest snapshot: %v; last %s", s1.ID, err, synced.Value)
	}
	t.Logf("destination copied S1: %s", synced.Value)
	linked, ok := findUnlinkSnapshot(unlinkSnapshots(t, ctx, source, unlinkImage), s1.ID)
	if !ok || linked.Namespace.Type != "mirror" || !slices.Contains(linked.Namespace.MirrorPeerUUIDs, c.peer) {
		t.Fatalf("S1 (%d) does not keep peer %s linked: %+v", s1.ID, c.peer, linked)
	}
	return s1
}

// moveToTrash removes S1 while a clone holds it, which leaves it in the trash
// namespace.
func (c *unlinkCase) moveToTrash(t *testing.T, s1 unlinkSnapshot) {
	t.Helper()
	source, id := c.mirror.Source.Client, strconv.FormatUint(s1.ID, 10)
	c.lab.ExecIn(source, "rbd", "clone", "--rbd-default-clone-format", "2", "--snap-id", id, unlinkImage, unlinkClone)
	c.lab.ExecIn(source, "rbd", "snap", "rm", "--snap-id", id, unlinkImage)
	c.requireTrashed(t, s1)
}

func (c *unlinkCase) requireTrashed(t *testing.T, s1 unlinkSnapshot) {
	t.Helper()
	listing := unlinkListing(t, c.lab.Ctx, c.mirror.Source.Client, unlinkImage)
	if snaps, err := parseUnlinkSnapshots(listing); err != nil || !trashedMirrorSnapshot(snaps, s1.ID, s1.Name) {
		t.Fatalf("S1 (%d) is not in the trash: %s %v", s1.ID, listing, err)
	}
	t.Logf("S1 (%d) is trashed: %s", s1.ID, listing)
}

// writeAndSnapshot rewrites the primary, takes a mirror snapshot and returns
// the written bytes.
func (c *unlinkCase) writeAndSnapshot(t *testing.T, seed int) []byte {
	t.Helper()
	data := c.write(t, seed)
	c.snapshot(t)
	return data
}

// waitUnlink waits until the receiver's log has the outcome of its unlink from
// S1.
func (c *unlinkCase) waitUnlink(t *testing.T, s1 unlinkSnapshot) {
	t.Helper()
	judged, err := harness.Poll(c.lab.Ctx, 4*time.Minute, 30*time.Second, 2*time.Second, func(probeCtx context.Context) (unlinkOutcome, bool, error) {
		log, err := unlinkReceiverLog(probeCtx, c.receiver)
		if err != nil {
			return unlinkOutcome{}, false, nil
		}
		got := readUnlinkOutcome(log, s1.ID)
		_, ready, err := classifyUnlink(s1.ID, got)
		return got, ready, err
	})
	if err != nil {
		t.Fatalf("receiver's unlink from trashed S1 (%d): %v; lines %q", s1.ID, err, judged.Value.Lines)
	}
	t.Logf("receiver's unlink from S1 (%d) after %s: %q", s1.ID, judged.Elapsed.Round(time.Second), judged.Value.Lines)
	if status, err := c.mirror.Forward.ImageStatus(c.lab.Ctx, unlinkImageName); err == nil {
		t.Logf("image status after the unlink: state=%s description=%q", status.State, status.Description)
	} else {
		t.Logf("image status after the unlink unavailable: %v", err)
	}
}

// requireLaterWrite requires that another write and mirror snapshot replicate.
func (c *unlinkCase) requireLaterWrite(t *testing.T) {
	t.Helper()
	fourth := c.writeAndSnapshot(t, 14)
	started := time.Now()
	c.waitReplica(t, fourth)
	t.Logf("a later write replicated %s after its snapshot: sha256=%x", time.Since(started).Round(time.Second), sha256.Sum256(fourth))
}

// finalLog returns the whole log of the receiver.
func (c *unlinkCase) finalLog(t *testing.T) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(c.lab.Ctx, 30*time.Second)
	defer cancel()
	log, err := unlinkReceiverLog(ctx, c.receiver)
	if err != nil {
		t.Fatalf("read receiver log after the later write replicated: %v", err)
	}
	return log
}

func (c *unlinkCase) write(t *testing.T, seed int) []byte {
	t.Helper()
	data := harness.RBDPayload(unlinkImageSize, seed)
	harness.RBDWriteRange(t, c.lab.Ctx, c.mirror.Source.Client, unlinkImage, unlinkImageSize, 0, data)
	return data
}

func (c *unlinkCase) snapshot(t *testing.T) {
	t.Helper()
	c.sourceRBD(t, "mirror", "image", "snapshot", unlinkImage)
}

// waitReplica waits until the destination has exactly the bytes want.
func (c *unlinkCase) waitReplica(t *testing.T, want []byte) {
	t.Helper()
	observed, err := harness.Poll(c.lab.Ctx, replicaTimeout, time.Minute, 2*time.Second, func(probe context.Context) (string, bool, error) {
		data, err := harness.RBDExport(probe, c.mirror.Destination.Client, unlinkImage)
		return fmt.Sprintf("%d bytes, %v", len(data), err), err == nil && bytes.Equal(data, want), nil
	})
	if err != nil {
		t.Fatalf("wait for exact replica of %s: %v, last %s", unlinkImage, err, observed.Value)
	}
}

// sourceRBD runs rbd on the source with the identity of the link.
func (c *unlinkCase) sourceRBD(t *testing.T, args ...string) {
	t.Helper()
	if _, err := c.mirror.Forward.SourceRBD(c.lab.Ctx, args...); err != nil {
		t.Fatal(err)
	}
}

func unlinkSourcePeer(t *testing.T, ctx context.Context, link *rbdmirror.Container) string {
	t.Helper()
	var info struct {
		Peers []struct {
			UUID     string `json:"uuid"`
			SiteName string `json:"site_name"`
		} `json:"peers"`
	}
	out, err := link.SourceRBD(ctx, "mirror", "pool", "info", unlinkPool, "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(out, &info); err != nil {
		t.Fatal(err)
	}
	for _, peer := range info.Peers {
		if peer.SiteName == "destination" && peer.UUID != "" {
			return peer.UUID
		}
	}
	t.Fatalf("source pool has no peer for the destination: %s", out)
	return ""
}

func unlinkListing(t *testing.T, ctx context.Context, client testcontainers.Container, image string) []byte {
	t.Helper()
	code, out, err := harness.ExecCombined(ctx, client, "rbd", "snap", "ls", "--all", "--format", "json", image)
	if err != nil || code != 0 {
		t.Fatalf("snap ls %s: exit %d, %v: %s", image, code, err, out)
	}
	return out
}

func unlinkSnapshots(t *testing.T, ctx context.Context, client testcontainers.Container, image string) []unlinkSnapshot {
	t.Helper()
	snaps, err := parseUnlinkSnapshots(unlinkListing(t, ctx, client, image))
	if err != nil {
		t.Fatal(err)
	}
	return snaps
}

// unlinkNewMirrorSnapshot returns the one complete primary mirror snapshot
// that the listing before did not hold.
func unlinkNewMirrorSnapshot(t *testing.T, ctx context.Context, client testcontainers.Container, before []byte) unlinkSnapshot {
	t.Helper()
	old, err := parseUnlinkSnapshots(before)
	if err != nil {
		t.Fatal(err)
	}
	var fresh []unlinkSnapshot
	for _, snap := range unlinkSnapshots(t, ctx, client, unlinkImage) {
		if _, ok := findUnlinkSnapshot(old, snap.ID); !ok {
			fresh = append(fresh, snap)
		}
	}
	if len(fresh) != 1 || fresh[0].Namespace.Type != "mirror" || fresh[0].Namespace.State != "primary" || fresh[0].Namespace.Complete == nil || !*fresh[0].Namespace.Complete {
		t.Fatalf("expected one new complete primary mirror snapshot: %+v", fresh)
	}
	return fresh[0]
}

func unlinkReceiverLog(ctx context.Context, daemon *rbdmirror.Daemon) (string, error) {
	logs, err := daemon.Logs(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = logs.Close() }()
	data, err := io.ReadAll(logs)
	return string(data), err
}
