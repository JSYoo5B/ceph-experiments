package mirror_demote_restart

import (
	"context"
	"errors"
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

func requireReceiverRuns(lab *harness.Lab) {
	lab.T.Helper()
	if state, err := receiver(lab).State(lab.Ctx); err != nil || !state.Running {
		lab.T.Fatalf("condition not established: the receiver does not run after its restart: %+v, %v", state, err)
	}
}

// work is what the receiver has done since its restart.
type work struct{ copyCompleted, replicaRemoved bool }

// waitForReceiver waits up to five minutes until the receiver has completed the stopped copy
// of one image and has removed the replica of the other one.
func waitForReceiver(lab *harness.Lab, image string, stopped mirrorSnapshot, removedImage string) work {
	lab.T.Helper()
	destination := lab.RBDMirror.Destination.Client
	got, err := lastState(lab.Ctx, 5*time.Minute, 20*time.Second, 2*time.Second, func(ctx context.Context) (work, bool, error) {
		snapshots, _, err := listSnapshots(ctx, destination, image)
		if err != nil {
			return work{}, false, err
		}
		completed, err := copyCompleted(snapshots, stopped)
		if err != nil {
			return work{}, false, err
		}
		listed, err := imageListed(ctx, destination, removedImage)
		w := work{copyCompleted: completed, replicaRemoved: !listed}
		return w, err == nil && w == work{true, true}, err
	})
	if err != nil {
		lab.T.Fatalf("read the state of the destination: %v", err)
	}
	lab.T.Logf("the receiver after its restart: %+v", got)
	return got
}

var errWindowEnded = errors.New("the time for the observation has ended")

// lastState reads until a state is final. If none is after the whole time, it reads once
// more, so that a state which is not final comes from a successful read at the end. A failed
// read is an error.
func lastState[T any](ctx context.Context, bound, readBound, interval time.Duration, read func(context.Context) (T, bool, error)) (T, error) {
	window, cancel := context.WithTimeoutCause(ctx, bound, errWindowEnded)
	defer cancel()
	result, err := harness.Poll(window, bound+readBound, readBound, interval, func(ctx context.Context) (T, bool, error) {
		state, final, err := read(ctx)
		if ctx.Err() != nil {
			return state, false, errors.Join(ctx.Err(), err)
		}
		return state, final, err
	})
	if err == nil {
		return result.Value, nil
	}
	if ctx.Err() != nil {
		return result.Value, ctx.Err()
	}
	if !errors.Is(context.Cause(window), errWindowEnded) || !errors.Is(err, context.DeadlineExceeded) {
		return result.Value, err
	}
	last, cancelLast := context.WithTimeout(ctx, readBound)
	defer cancelLast()
	state, _, err := read(last)
	return state, errors.Join(last.Err(), err)
}
