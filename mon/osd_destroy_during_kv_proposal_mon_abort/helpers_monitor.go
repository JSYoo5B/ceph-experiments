package osd_destroy_during_kv_proposal_mon_abort

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

// monitorAt is a monitor with its address for mon_host.
type monitorAt struct {
	*ceph.MonitorContainer
	address string
}

// monitor is what the leader showed. Crash is the report in its log, if it has
// one.
type monitor struct {
	Running bool
	Crash   string
}

// crashReport returns the failed assertion that ended a monitor. It is empty if
// log does not end in an abort.
func crashReport(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	return strings.TrimSuffix(strings.TrimSpace(condition), ")")
}

func findLeader(lab *harness.Lab) monitorAt {
	lab.T.Helper()
	quorum := harness.Decode[struct {
		Leader string `json:"quorum_leader_name"`
		Map    struct {
			Mons []struct {
				Name      string `json:"name"`
				Addresses struct {
					Vector []struct {
						Type    string `json:"type"`
						Address string `json:"addr"`
					} `json:"addrvec"`
				} `json:"public_addrs"`
			} `json:"mons"`
		} `json:"monmap"`
	}](lab.T, lab.Exec("ceph", "quorum_status", "--format", "json"))
	address := ""
	for _, mon := range quorum.Map.Mons {
		for _, a := range mon.Addresses.Vector {
			if mon.Name == quorum.Leader && a.Type == "v2" {
				address = "v2:" + a.Address
			}
		}
	}
	for _, mon := range monitors(lab) {
		if mon.DaemonName == quorum.Leader && address != "" {
			return monitorAt{mon, address}
		}
	}
	lab.T.Fatalf("no container has the leader %q with the address %q", quorum.Leader, address)
	return monitorAt{}
}

func monitors(lab *harness.Lab) []*ceph.MonitorContainer {
	lab.T.Helper()
	mons, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	return mons
}

// delayPacketsToOtherMonitors makes every packet of the leader to another monitor wait. The
// delay must be less than the lease of five seconds, or the quorum is lost.
func delayPacketsToOtherMonitors(lab *harness.Lab, leader monitorAt, delay time.Duration) {
	lab.T.Helper()
	facts, err := ceph.FactsOf(lab.Cluster)
	if err != nil {
		lab.T.Fatal(err)
	}
	profile := fault.NetworkProfile{HelperImage: fault.NetemHelperImage, Plane: ceph.PublicNetworkPlane, Delay: delay}
	for _, mon := range monitors(lab) {
		if mon.DaemonName == leader.DaemonName {
			continue
		}
		inspect, err := mon.Inspect(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		endpoint := inspect.NetworkSettings.Networks[facts.NetworkName]
		if endpoint == nil || !endpoint.IPAddress.IsValid() {
			lab.T.Fatalf("mon.%s has no endpoint on %s", mon.DaemonName, facts.NetworkName)
		}
		profile.Peers = append(profile.Peers, fault.NetworkPeer{Addr: endpoint.IPAddress})
	}
	lease, err := fault.ApplyNetworkProfile(lab.Ctx, lab.Cluster, leader.Container, profile)
	if lease != nil {
		lab.T.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			// The leader of an affected version has ended, and its network with it.
			if err := lease.Restore(ctx); err != nil {
				lab.T.Log(err)
			}
		})
	}
	if err != nil {
		lab.T.Fatal(err)
	}
}

// readMonitor reads the state and the log of a monitor. ceph-mon is the first
// process of its container, so the container stops with it.
func readMonitor(lab *harness.Lab, mon monitorAt) monitor {
	lab.T.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	state, err := mon.State(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	logs, err := mon.Logs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		lab.T.Fatal(err)
	}
	m := monitor{Running: state.Running, Crash: crashReport(string(log))}
	lab.T.Logf("mon.%s: %+v", mon.DaemonName, m)
	return m
}

func requireRunning(t *testing.T, m monitor) {
	t.Helper()
	if !m.Running {
		t.Fatalf("control not established: the leader after a destruction without another change: %+v", m)
	}
}
