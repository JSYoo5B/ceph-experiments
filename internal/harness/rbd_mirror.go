package harness

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	rbdmirror "github.com/JSYoo5B/ceph-testcontainers-go/rbd/mirror"
)

// RBDMirrorPair is the mirror of setup.yaml. Forward replicates from Source to
// Destination, and Reverse, which only a two-way mirror has, the way back.
type RBDMirrorPair struct {
	Source, Destination Site
	Forward, Reverse    *rbdmirror.Container
}

// startRBDMirror initializes the pool on both clusters, starts a receiver for
// each direction and waits until the senders know their peers.
func (l *Lab) startRBDMirror(setup RBDMirrorSetup) {
	l.T.Helper()
	p := RBDMirrorPair{Source: l.On(setup.From), Destination: l.On(setup.To)}
	for _, s := range []Site{p.Source, p.Destination} {
		l.ExecIn(s.Client, "rbd", "pool", "init", setup.Pool)
		l.WaitClean(s)
	}
	p.Forward = rbdMirrorLink(l.T, l.Ctx, p.Source.Cluster, p.Destination.Cluster, l.Image, setup.Pool, setup.From, setup.To)
	if setup.TwoWay {
		p.Reverse = rbdMirrorLink(l.T, l.Ctx, p.Destination.Cluster, p.Source.Cluster, l.Image, setup.Pool, setup.To, setup.From)
	}
	rbdMirrorWaitTransmitPeer(l.T, l.Ctx, p.Forward.SourceRBD, setup.Pool, setup.To)
	if setup.TwoWay {
		rbdMirrorWaitTransmitPeer(l.T, l.Ctx, p.Reverse.SourceRBD, setup.Pool, setup.From)
	}
	l.RBDMirror = p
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
