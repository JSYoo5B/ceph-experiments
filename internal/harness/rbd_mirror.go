package harness

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
	rbdmirror "github.com/JSYoo5B/ceph-testcontainers-go/rbd/mirror"
	"github.com/testcontainers/testcontainers-go"
)

// RBDMirrorPair is two clusters whose pool replicates by snapshots. Forward
// replicates from Source to Destination. Reverse, for the way back after a
// failover, is nil in a one-way pair.
type RBDMirrorPair struct {
	Source, Destination Site
	Forward, Reverse    *rbdmirror.Container
}

// StartRBDMirror initializes pool on the two clusters of l and starts the
// receiver of the destination and, for a two-way pair, that of the source. It
// returns once the senders know their peers.
func (l *Lab) StartRBDMirror(pool string, twoWay bool) RBDMirrorPair {
	l.T.Helper()
	if len(l.Sites) != 2 {
		l.T.Fatalf("an RBD mirror needs two clusters, got %d", len(l.Sites))
	}
	p := RBDMirrorPair{Source: l.Sites[0], Destination: l.Sites[1]}
	for _, s := range l.Sites {
		l.ExecIn(s.Client, "rbd", "pool", "init", pool)
		l.WaitClean(s)
	}
	p.Forward = rbdMirrorLink(l.T, l.Ctx, p.Source.Cluster, p.Destination.Cluster, l.Image, pool, "source", "destination")
	if twoWay {
		p.Reverse = rbdMirrorLink(l.T, l.Ctx, p.Destination.Cluster, p.Source.Cluster, l.Image, pool, "destination", "source")
	}
	rbdMirrorWaitTransmitPeer(l.T, l.Ctx, p.Forward.SourceRBD, pool, "destination")
	if twoWay {
		rbdMirrorWaitTransmitPeer(l.T, l.Ctx, p.Reverse.SourceRBD, pool, "source")
	}
	return p
}

// ImportRBDImage creates image on s with the content data. args are further
// arguments of rbd import.
func (l *Lab) ImportRBDImage(s Site, image string, data []byte, args ...string) {
	l.T.Helper()
	const seed = "/tmp/rbd-import-seed"
	if err := s.Client.CopyToContainer(l.Ctx, data, seed, 0o600); err != nil {
		l.T.Fatal(err)
	}
	l.ExecIn(s.Client, append([]string{"rbd", "import", seed, image, "--no-progress"}, args...)...)
	l.ExecIn(s.Client, "rm", "-f", seed)
}

// RequireFailback completes the planned failover of image, which is demoted on
// the source and has the content data on both sides. It promotes the
// destination without force, requires the new roles, and requires that the next
// write and snapshot of the new primary replicate back to the source.
func (p RBDMirrorPair) RequireFailback(l *Lab, image string, data []byte) {
	l.T.Helper()
	const offset, length = 2 << 20, 1 << 20
	if p.Reverse == nil || len(data) < offset+length {
		l.T.Fatalf("a failback needs a two-way pair and an image of at least %d bytes, got %d", offset+length, len(data))
	}
	rbdMirrorPromote(l.T, l.Ctx, p.Destination.Client, image)
	rbdMirrorAssertPrimary(l.T, l.Ctx, p.Destination.Client, image, true)
	rbdMirrorAssertPrimary(l.T, l.Ctx, p.Source.Client, image, false)
	final := bytes.Clone(data)
	patch := RBDMirrorPayload(length, 89)
	copy(final[offset:], patch)
	RBDMirrorWriteRange(l.T, l.Ctx, p.Destination.Client, image, uint64(len(data)), offset, patch)
	RBDMirrorCommand(l.T, l.Ctx, p.Reverse.SourceRBD, "mirror", "image", "snapshot", image)
	RBDMirrorWaitBytes(l.T, l.Ctx, p.Source.Client, image, final)
	l.T.Logf("%s was promoted without force and replicated back", image)
}

// RBDMirrorExec returns the exit code and both output streams
// interleaved, so that a caller which retries can report why a command failed.
func RBDMirrorExec(ctx context.Context, client testcontainers.Container, args ...string) (int, []byte, error) {
	code, out, err := execContainer(ctx, client, true, args...)
	return code, []byte(out), err
}

func RBDMirrorWaitBytes(t *testing.T, ctx context.Context, client testcontainers.Container, image string, want []byte) {
	t.Helper()
	observed, err := Poll(ctx, 4*time.Minute, time.Minute, 2*time.Second, func(probe context.Context) (string, bool, error) {
		data, err := RBDMirrorExport(probe, client, image)
		return fmt.Sprintf("%d bytes, %v", len(data), err), err == nil && bytes.Equal(data, want), nil
	})
	if err != nil {
		t.Fatalf("wait for exact replica of %s: %v, last %s", image, err, observed.Value)
	}
}

func RBDMirrorVerifyBytes(t *testing.T, ctx context.Context, client testcontainers.Container, image string, want []byte) {
	t.Helper()
	data, err := RBDMirrorExport(ctx, client, image)
	if err != nil || !bytes.Equal(data, want) {
		t.Fatalf("verify %s: %d bytes, expected %d matching bytes, error %v", image, len(data), len(want), err)
	}
}

func rbdMirrorLink(t *testing.T, ctx context.Context, source, destination *ceph.Container, image, pool, sourceSite, destinationSite string) *rbdmirror.Container {
	t.Helper()
	link, err := rbdmirror.Run(ctx, image, rbdmirror.WithConfig(rbdmirror.Config{
		Source: source, Destination: destination, Pool: pool,
		SourceSite: sourceSite, DestinationSite: destinationSite,
	}))
	if link != nil {
		t.Cleanup(func() {
			ReleaseAfterDiagnostics(t, 2*time.Minute, func(ctx context.Context) {
				for _, daemon := range link.Daemons() {
					LogContainer(t, ctx, "rbd-mirror "+destinationSite+"/"+daemon.DaemonName, daemon.Container)
				}
			}, func(ctx context.Context) {
				if err := link.Terminate(ctx); err != nil {
					t.Errorf("terminate rbdmirror link: %v", err)
				}
			})
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	return link
}

func RBDMirrorExport(probeCtx context.Context, client testcontainers.Container, image string) ([]byte, error) {
	code, out, err := RBDMirrorExec(probeCtx, client, "rm", "-f", "/tmp/rbd-mirror-result")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("remove previous export: exit %d, %v: %s", code, err, out)
	}
	code, out, err = RBDMirrorExec(probeCtx, client, "rbd", "export", image, "/tmp/rbd-mirror-result", "--no-progress")
	if err != nil || code != 0 {
		return nil, fmt.Errorf("export exit %d, %v: %s", code, err, out)
	}
	reader, err := client.CopyFileFromContainer(probeCtx, "/tmp/rbd-mirror-result")
	if err != nil {
		return nil, err
	}
	defer func() { _ = reader.Close() }()
	return io.ReadAll(reader)
}

func RBDMirrorPayload(size, seed int) []byte {
	data := make([]byte, size)
	for i := range data {
		data[i] = byte((i*37+seed)%251 + 1)
	}
	return data
}

// RBDMirrorWriteRange writes data at offset of an image with size bytes.
func RBDMirrorWriteRange(t *testing.T, ctx context.Context, client testcontainers.Container, image string, size, offset uint64, data []byte) {
	t.Helper()
	if offset > size || uint64(len(data)) > size-offset {
		t.Fatal("RBD fixture write exceeds image bounds")
	}
	diff := []byte("rbd diff v1\n")
	diff = append(diff, 's')
	diff = binary.LittleEndian.AppendUint64(diff, size)
	diff = append(diff, 'w')
	diff = binary.LittleEndian.AppendUint64(diff, offset)
	diff = binary.LittleEndian.AppendUint64(diff, uint64(len(data)))
	diff = append(diff, data...)
	diff = append(diff, 'e')
	const path = "/tmp/rbd-fixture-write.diff"
	if err := client.CopyToContainer(ctx, diff, path, 0o600); err != nil {
		t.Fatal(err)
	}
	ExecOutput(t, ctx, client, "rbd", "import-diff", path, image, "--no-progress")
	ExecOutput(t, ctx, client, "rm", "-f", path)
}

func RBDMirrorCommand(t *testing.T, ctx context.Context, command func(context.Context, ...string) ([]byte, error), args ...string) []byte {
	t.Helper()
	out, err := command(ctx, args...)
	if err != nil {
		t.Fatalf("RBD %s: %v", strings.Join(args, " "), err)
	}
	return out
}

func rbdMirrorWaitTransmitPeer(t *testing.T, parent context.Context, command func(context.Context, ...string) ([]byte, error), pool, site string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	var last string
	for {
		attempt, stop := context.WithTimeout(ctx, 15*time.Second)
		data, err := command(attempt, "mirror", "pool", "info", pool, "--format", "json")
		if err == nil {
			var info struct {
				Peers []struct {
					UUID       string
					Direction  string
					SiteName   string `json:"site_name"`
					MirrorUUID string `json:"mirror_uuid"`
				}
			}
			if err := json.Unmarshal(data, &info); err != nil {
				stop()
				t.Fatal(err)
			}
			last = string(data)
			for _, peer := range info.Peers {
				if peer.SiteName == site && peer.UUID != "" && peer.MirrorUUID != "" && (peer.Direction == "tx-only" || peer.Direction == "rx-tx") {
					stop()
					t.Logf("RBD pool %s native transmit peer %s is ready: direction=%s mirror_uuid=%s", pool, site, peer.Direction, peer.MirrorUUID)
					return
				}
			}
		} else {
			last = err.Error()
		}
		stop()
		select {
		case <-ctx.Done():
			t.Fatalf("wait for RBD transmit peer %s: %v; %s", site, ctx.Err(), last)
		case <-time.After(2 * time.Second):
		}
	}
}

func rbdMirrorPromote(t *testing.T, parent context.Context, client testcontainers.Container, image string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	var last string
	for {
		attempt, stop := context.WithTimeout(ctx, 15*time.Second)
		code, out, err := RBDMirrorExec(attempt, client, "rbd", "mirror", "image", "promote", image)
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

func rbdMirrorAssertPrimary(t *testing.T, ctx context.Context, client testcontainers.Container, image string, expected bool) {
	t.Helper()
	var info map[string]json.RawMessage
	if err := json.Unmarshal([]byte(ExecOutput(t, ctx, client, "rbd", "info", image, "--format", "json")), &info); err != nil {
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

// RBDMirrorLimitCopy limits only the source OSD's traffic to this receiver.
// The helper runs in the disposable OSD's network namespace.
func RBDMirrorLimitCopy(t *testing.T, ctx context.Context, source *ceph.Container, daemon *rbdmirror.Daemon) *fault.NetworkProfileLease {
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

// RBDMirrorKillReceiver interrupts the copy without a graceful shutdown.
func RBDMirrorKillReceiver(t *testing.T, parent context.Context, ctr *rbdmirror.Daemon) {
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
