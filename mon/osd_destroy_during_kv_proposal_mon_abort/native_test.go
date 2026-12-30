package osd_destroy_during_kv_proposal_mon_abort_test

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

//go:embed destroy.py
var destroyProgram string

// TestDestroyDuringProposal reports whether the destruction of an OSD aborts the
// leader while the monitors commit a config-key change.
func TestDestroyDuringProposal(t *testing.T) {
	// Given two stopped OSDs with a config-key each. A message of the leader needs
	// two seconds to the other monitors, and one of the OSDs can be destroyed.
	lab := harness.Start(t)
	for _, id := range []int{1, 2} {
		stop(t, lab, id)
		lab.Exec("ceph", "config-key", "set", fmt.Sprintf("daemon-private/osd.%d/probe", id), "1")
	}
	leader, address := findLeader(t, lab)
	delay(t, lab, leader)
	if r := destroy(t, lab, address, 1); r.Destroy == nil || r.Destroy.Code != 0 {
		t.Fatalf("control not established: the destruction without a config-key change: %+v", r)
	}
	if m := readMonitor(t, lab, leader); !m.Running {
		t.Fatalf("control not established: the leader after it: %+v", m)
	}
	time.Sleep(5 * time.Second)

	// When the other one is destroyed while a config-key change waits for them.
	r := destroy(t, lab, address, 2, "tc-probe")

	// Then an affected leader aborts, because the service of the config-keys has
	// nothing that it could propose, and a fixed one does one after the other.
	lab.Report(judge(r, readMonitor(t, lab, leader)))
}

// stop stops an OSD and marks it down.
func stop(t *testing.T, lab *harness.Lab, id int) {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, osd := range osds {
		if osd.ID != id {
			continue
		}
		timeout := 30 * time.Second
		if err := osd.Stop(lab.Ctx, &timeout); err != nil {
			t.Fatal(err)
		}
		lab.Exec("ceph", "osd", "down", fmt.Sprint(id))
		return
	}
	t.Fatalf("no container has osd.%d", id)
}

// findLeader returns the container of the leader and its address for mon_host.
func findLeader(t *testing.T, lab *harness.Lab) (*ceph.MonitorContainer, string) {
	t.Helper()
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
	}](t, lab.Exec("ceph", "quorum_status", "--format", "json"))
	address := ""
	for _, mon := range quorum.Map.Mons {
		for _, a := range mon.Addresses.Vector {
			if mon.Name == quorum.Leader && a.Type == "v2" {
				address = "v2:" + a.Address
			}
		}
	}
	for _, mon := range monitors(t, lab) {
		if mon.DaemonName == quorum.Leader && address != "" {
			return mon, address
		}
	}
	t.Fatalf("no container has the leader %q with the address %q", quorum.Leader, address)
	return nil, ""
}

func monitors(t *testing.T, lab *harness.Lab) []*ceph.MonitorContainer {
	t.Helper()
	mons, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	return mons
}

// delay makes every packet of the leader to another monitor wait for two seconds,
// which is less than the lease of five seconds.
func delay(t *testing.T, lab *harness.Lab, leader *ceph.MonitorContainer) {
	t.Helper()
	facts, err := ceph.FactsOf(lab.Cluster)
	if err != nil {
		t.Fatal(err)
	}
	profile := fault.NetworkProfile{HelperImage: fault.NetemHelperImage, Plane: ceph.PublicNetworkPlane, Delay: 2 * time.Second}
	for _, mon := range monitors(t, lab) {
		if mon.DaemonName == leader.DaemonName {
			continue
		}
		inspect, err := mon.Inspect(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		endpoint := inspect.NetworkSettings.Networks[facts.NetworkName]
		if endpoint == nil || !endpoint.IPAddress.IsValid() {
			t.Fatalf("mon.%s has no endpoint on %s", mon.DaemonName, facts.NetworkName)
		}
		profile.Peers = append(profile.Peers, fault.NetworkPeer{Addr: endpoint.IPAddress})
	}
	lease, err := fault.ApplyNetworkProfile(lab.Ctx, lab.Cluster, leader.Container, profile)
	if lease != nil {
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			// The leader of an affected version has ended, and its network with it.
			if err := lease.Restore(ctx); err != nil {
				t.Log(err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
}

// destroy destroys an OSD, during the change of a config-key if one is given.
func destroy(t *testing.T, lab *harness.Lab, address string, id int, key ...string) replies {
	t.Helper()
	r := harness.Decode[replies](t, lab.Python(destroyProgram, append([]string{address, fmt.Sprint(id)}, key...)...))
	t.Logf("destroy osd.%d during %q: %v", id, key, r)
	return r
}

// readMonitor reads the state and the log of a monitor. ceph-mon is the first
// process of its container, so the container stops with it.
func readMonitor(t *testing.T, lab *harness.Lab, mon *ceph.MonitorContainer) monitor {
	t.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
	state, err := mon.State(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	logs, err := mon.Logs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	log, err := io.ReadAll(logs)
	if err := errors.Join(err, logs.Close()); err != nil {
		t.Fatal(err)
	}
	m := monitor{Running: state.Running, Crash: crashReport(string(log))}
	t.Logf("mon.%s: %+v", mon.DaemonName, m)
	return m
}
