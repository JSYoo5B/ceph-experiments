package mirror_resume_checkpoint_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	rbdmirror "github.com/JSYoo5B/ceph-testcontainers-go/rbd/mirror"
	"github.com/testcontainers/testcontainers-go"
)

// requireFailback completes the planned failover of image, which is demoted on
// the source and has the content data on both sides. It promotes the
// destination without force, requires the new roles, and requires that the next
// write and snapshot of the new primary replicate back to the source.
func requireFailback(t *testing.T, ctx context.Context, mirror harness.RBDMirrorPair, image string, data []byte) {
	t.Helper()
	const offset, length = 2 << 20, 1 << 20
	source, destination := mirror.Source.Client, mirror.Destination.Client
	promote(t, ctx, destination, image)
	requirePrimary(t, ctx, destination, image, true)
	requirePrimary(t, ctx, source, image, false)
	final := bytes.Clone(data)
	patch := harness.RBDPayload(length, 89)
	copy(final[offset:], patch)
	harness.RBDWriteRange(t, ctx, destination, image, uint64(len(data)), offset, patch)
	if _, err := mirror.Reverse.SourceRBD(ctx, "mirror", "image", "snapshot", image); err != nil {
		t.Fatal(err)
	}
	harness.RBDWaitBytes(t, ctx, source, image, final)
	t.Logf("%s was promoted without force and replicated back", image)
}

// promote retries until the demotion has reached the destination.
func promote(t *testing.T, parent context.Context, client testcontainers.Container, image string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var last string
	for {
		attempt, stop := context.WithTimeout(ctx, 15*time.Second)
		code, out, err := harness.ExecCombined(attempt, client, "rbd", "mirror", "image", "promote", image)
		stop()
		if err == nil && code == 0 {
			return
		}
		last = fmt.Sprintf("exit=%d error=%v output=%s", code, err, out)
		select {
		case <-ctx.Done():
			t.Fatalf("wait for propagated demotion and promote %s: %v; %s", image, ctx.Err(), last)
		case <-ticker.C:
		}
	}
}

func requirePrimary(t *testing.T, ctx context.Context, client testcontainers.Container, image string, expected bool) {
	t.Helper()
	var info map[string]json.RawMessage
	if err := json.Unmarshal([]byte(harness.ExecOutput(t, ctx, client, "rbd", "info", image, "--format", "json")), &info); err != nil {
		t.Fatal(err)
	}
	var mirroring map[string]any
	if err := json.Unmarshal(info["mirroring"], &mirroring); err != nil {
		t.Fatal(err)
	}
	globalID, _ := mirroring["global_id"].(string)
	if mirroring["mode"] != "snapshot" || mirroring["state"] != "enabled" || globalID == "" || mirroring["primary"] != expected {
		t.Fatalf("%s has unexpected mirroring info: %+v; want snapshot mirroring primary=%v", image, mirroring, expected)
	}
}

// limitCopy limits only the source OSD's traffic to this receiver.
// The netem helper runs in the disposable OSD's network namespace.
func limitCopy(t *testing.T, ctx context.Context, source *ceph.Container, daemon *rbdmirror.Daemon) *fault.NetworkProfileLease {
	t.Helper()
	facts, err := ceph.FactsOf(source)
	if err != nil {
		t.Fatal(err)
	}
	osds, err := source.OSDs(ctx)
	if err != nil || len(osds) != 1 || facts.UsesHostNetwork {
		t.Fatalf("expected one bridge OSD: %d OSDs, %v", len(osds), err)
	}
	inspect, err := daemon.Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	endpoint := inspect.NetworkSettings.Networks[facts.NetworkName]
	if endpoint == nil || !endpoint.IPAddress.IsValid() {
		t.Fatalf("daemon %s has no endpoint on %s", daemon.DaemonName, facts.NetworkName)
	}
	// Only the source OSD's packets to the forward receiver are limited; the
	// source client and the reverse receiver keep their full-speed paths.
	limit := fault.NetworkProfile{HelperImage: fault.NetemHelperImage, Plane: ceph.PublicNetworkPlane, Peer: endpoint.IPAddress, Rate: 2 * fault.MegabitPerSecond}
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
func killReceiver(t *testing.T, parent context.Context, ctr *rbdmirror.Daemon) {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	if output, err := exec.CommandContext(ctx, "docker", "kill", "--signal=KILL", ctr.GetContainerID()).CombinedOutput(); err != nil {
		t.Fatalf("kill receiver: %v %s", err, output)
	}
	for {
		state, err := ctr.State(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !state.Running {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("killed container %s still running: %v", ctr.GetContainerID(), ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func requireBytes(t *testing.T, ctx context.Context, client testcontainers.Container, image string, want []byte) {
	t.Helper()
	data, err := harness.RBDExport(ctx, client, image)
	if err != nil || !bytes.Equal(data, want) {
		t.Fatalf("verify %s: %d bytes, expected %d matching bytes, error %v", image, len(data), len(want), err)
	}
}
