package health_mute_bad_ttl_abort_test

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// TestHealthMuteBadTTL reports whether a health mute with a duration in an
// unknown unit aborts the leading monitor.
func TestHealthMuteBadTTL(t *testing.T) {
	// Given three monitors in quorum that accept a mute for one hour.
	lab := harness.Start(t)
	leader := requireQuorum(t, lab)
	requireMuteAccepted(t, lab, "1h")

	// When the same mute names the unknown unit "zz".
	reply := mute(t, lab, "1zz")

	// Then an affected leader aborts on the exception of the duration parser,
	// and a fixed one refuses the command with EINVAL and stays in quorum.
	lab.Report(judge(leader, reply, readMonitors(t, lab)))
}

// quorumStatus is the part of "ceph quorum_status" that the test reads.
type quorumStatus struct {
	Leader string   `json:"quorum_leader_name"`
	Names  []string `json:"quorum_names"`
}

// requireQuorum requires that all three monitors are in quorum and returns the
// name of the leader.
func requireQuorum(t *testing.T, lab *harness.Lab) string {
	t.Helper()
	status := harness.Decode[quorumStatus](t, lab.Exec("ceph", "quorum_status", "--format", "json"))
	if len(status.Names) != 3 || !slices.Contains(status.Names, status.Leader) {
		t.Fatalf("no quorum of three monitors: %+v", status)
	}
	t.Logf("quorum %v, leader mon.%s", status.Names, status.Leader)
	return status.Leader
}

// mute mutes OSD_DOWN for ttl. The mute is sticky because no such alert is
// raised. A client whose monitor goes away sends the command again to the next
// one and gets no answer once the quorum is lost.
func mute(t *testing.T, lab *harness.Lab, ttl string) muteReply {
	t.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv:    []string{"ceph", "health", "mute", "OSD_DOWN", ttl, "--sticky"},
		Timeout: 45 * time.Second, MaxStdout: 16 << 10, MaxStderr: 16 << 10, Label: "health mute",
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		t.Fatalf("mute for %s: %v", ttl, err)
	}
	reply := muteReply{Answered: !result.TimedOut, ExitCode: result.ExitCode, Stderr: string(result.Stderr)}
	t.Logf("mute for %s: %+v", ttl, reply)
	return reply
}

// requireMuteAccepted requires that a mute for ttl succeeds and is listed.
func requireMuteAccepted(t *testing.T, lab *harness.Lab, ttl string) {
	t.Helper()
	if reply := mute(t, lab, ttl); !reply.Answered || reply.ExitCode != 0 {
		t.Fatalf("mute for %s was not accepted: %+v", ttl, reply)
	}
	health := harness.Decode[struct {
		Mutes []struct {
			Code string `json:"code"`
			TTL  string `json:"ttl"`
		} `json:"mutes"`
	}](t, lab.Exec("ceph", "health", "detail", "--format", "json"))
	if len(health.Mutes) != 1 || health.Mutes[0].Code != "OSD_DOWN" || health.Mutes[0].TTL == "" {
		t.Fatalf("the mute for %s is not listed: %+v", ttl, health)
	}
}

// readMonitors reads the state and the log of every monitor. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(t *testing.T, lab *harness.Lab) []monitor {
	t.Helper()
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	var mons []monitor
	for _, m := range containers {
		state, err := m.State(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		logs, err := m.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		mon := monitor{Name: m.DaemonName, Running: state.Running, Abort: abortCause(string(log))}
		if mon.Running {
			// The admin socket answers without a quorum.
			raw, err := m.AdminSocket(lab.Ctx, "mon_status")
			if err != nil {
				t.Fatalf("mon.%s: %v", mon.Name, err)
			}
			var status struct {
				Quorum []int `json:"quorum"`
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				t.Fatalf("mon.%s: %v", mon.Name, err)
			}
			mon.Quorum = len(status.Quorum)
		}
		t.Logf("monitor %+v, exit code %d", mon, state.ExitCode)
		mons = append(mons, mon)
	}
	return mons
}
