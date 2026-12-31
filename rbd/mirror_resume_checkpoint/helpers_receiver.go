package mirror_resume_checkpoint

import (
	"context"
	"os/exec"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	rbdmirror "github.com/JSYoo5B/ceph-testcontainers-go/rbd/mirror"
)

// receiver returns the rbd-mirror daemon that copies from the source to the destination.
func receiver(lab *harness.Lab) *rbdmirror.Daemon { return lab.RBDMirror.Forward.Daemons()[0] }

// limitReceiver limits what the OSD of the source sends to the receiver. Other traffic of the
// OSD keeps its speed. The limit is in the network namespace of the OSD's container.
func limitReceiver(lab *harness.Lab, rate fault.NetworkRate) *fault.NetworkProfileLease {
	lab.T.Helper()
	source := lab.RBDMirror.Source.Cluster
	facts, err := ceph.FactsOf(source)
	if err != nil {
		lab.T.Fatal(err)
	}
	osds, err := source.OSDs(lab.Ctx)
	if err != nil || len(osds) != 1 || facts.UsesHostNetwork {
		lab.T.Fatalf("the source does not have one OSD on a bridge network: %d OSDs, %v", len(osds), err)
	}
	inspect, err := receiver(lab).Inspect(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	endpoint := inspect.NetworkSettings.Networks[facts.NetworkName]
	if endpoint == nil || !endpoint.IPAddress.IsValid() {
		lab.T.Fatalf("the receiver has no address on %s", facts.NetworkName)
	}
	lease, err := fault.ApplyNetworkProfile(lab.Ctx, source, osds[0].Container, fault.NetworkProfile{
		HelperImage: fault.NetemHelperImage, Plane: ceph.PublicNetworkPlane, Peer: endpoint.IPAddress, Rate: rate,
	})
	if lease != nil {
		lab.T.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := lease.Restore(ctx); err != nil {
				lab.T.Error(err)
			}
		})
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	return lease
}

func restoreLink(lab *harness.Lab, slowLink *fault.NetworkProfileLease) {
	lab.T.Helper()
	if err := slowLink.Restore(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
}

// killReceiver sends SIGKILL to the receiver, so that it cannot finish its work, and waits
// for its end.
func killReceiver(lab *harness.Lab) {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, 30*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(ctx, "docker", "kill", "--signal=KILL", receiver(lab).GetContainerID()).CombinedOutput(); err != nil {
		lab.T.Fatalf("kill the receiver: %v: %s", err, out)
	}
	for {
		state, err := receiver(lab).State(ctx)
		if err != nil {
			lab.T.Fatalf("wait for the end of the receiver: %v", err)
		}
		if !state.Running {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func startReceiver(lab *harness.Lab) {
	lab.T.Helper()
	if err := receiver(lab).Start(lab.Ctx); err != nil {
		lab.T.Fatal(err)
	}
}
