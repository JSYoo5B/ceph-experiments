package harness

import (
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	rbdmirror "github.com/JSYoo5B/ceph-testcontainers-go/rbd/mirror"
)

// LimitRBDCopy limits only the source OSD's traffic to this receiver.
// The helper runs in the disposable OSD's network namespace.
func LimitRBDCopy(t *testing.T, ctx context.Context, source *ceph.Container, daemon *rbdmirror.Daemon) *fault.NetworkProfileLease {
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

// KillRBDReceiver interrupts the copy without a graceful shutdown.
func KillRBDReceiver(t *testing.T, parent context.Context, ctr *rbdmirror.Daemon) {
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
