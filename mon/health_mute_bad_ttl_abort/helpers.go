package health_mute_bad_ttl_abort

import (
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// muteReply is the answer to a mute, if there was one.
type muteReply struct {
	Answered bool
	ExitCode int
	Stderr   string
}

// refusedFor reports whether the answer is EINVAL with this message.
func (r muteReply) refusedFor(message string) bool {
	return r.Answered && r.ExitCode == 22 && strings.Contains(r.Stderr, message)
}

// monitor is what a monitor showed after the mute.
type monitor struct {
	Running bool
	// Quorum is the number of monitors that a running one sees in quorum.
	Quorum int
	// Abort is the exception that ended the monitor, if its log shows one.
	Abort string
}

func (m monitor) abortedOnDuration() bool { return !m.Running && m.Abort == "std::invalid_argument" }

func allInQuorumOfThree(mons map[string]monitor) bool {
	for _, m := range mons {
		if !m.Running || m.Abort != "" || m.Quorum != 3 {
			return false
		}
	}
	return len(mons) == 3
}

// abortCause returns the exception that the C++ runtime names in log before the
// signal handler of the daemon reports the abort. It is empty without both.
func abortCause(log string) string {
	_, after, thrown := strings.Cut(log, "terminate called after throwing an instance of '")
	cause, after, _ := strings.Cut(after, "'")
	if !thrown || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	return cause
}

// healthMute runs "ceph health mute". A client whose monitor goes away sends the command
// again to the next one and gets no answer once the quorum is lost, so the command has 45
// seconds.
func healthMute(lab *harness.Lab, args ...string) muteReply {
	lab.T.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv:    append([]string{"ceph", "health", "mute"}, args...),
		Timeout: 45 * time.Second, MaxStdout: 16 << 10, MaxStderr: 16 << 10, Label: "health mute",
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		lab.T.Fatalf("health mute %q: %v", args, err)
	}
	reply := muteReply{Answered: !result.TimedOut, ExitCode: result.ExitCode, Stderr: string(result.Stderr)}
	lab.T.Logf("health mute %q: %+v", args, reply)
	return reply
}

// readMonitors reads the state and the log of the three monitors, by name. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(lab *harness.Lab) map[string]monitor {
	lab.T.Helper()
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil || len(containers) != 3 {
		lab.T.Fatalf("got %d monitors, want 3: %v", len(containers), err)
	}
	mons := map[string]monitor{}
	for _, m := range containers {
		state, err := m.State(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		logs, err := m.Logs(lab.Ctx)
		if err != nil {
			lab.T.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			lab.T.Fatal(err)
		}
		mon := monitor{Running: state.Running, Abort: abortCause(string(log))}
		if mon.Running {
			// The admin socket answers without a quorum.
			raw, err := m.AdminSocket(lab.Ctx, "mon_status")
			if err != nil {
				lab.T.Fatalf("mon.%s: %v", m.DaemonName, err)
			}
			var status struct {
				Quorum []int `json:"quorum"`
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				lab.T.Fatalf("mon.%s: %v", m.DaemonName, err)
			}
			mon.Quorum = len(status.Quorum)
		}
		lab.T.Logf("mon.%s: %+v, exit code %d", m.DaemonName, mon, state.ExitCode)
		mons[m.DaemonName] = mon
	}
	return mons
}

// requireQuorum requires that this number of monitors is in quorum and returns the name of
// the leader.
func requireQuorum(lab *harness.Lab, size int) string {
	lab.T.Helper()
	status := harness.Decode[struct {
		Leader string   `json:"quorum_leader_name"`
		Names  []string `json:"quorum_names"`
	}](lab.T, lab.Exec("ceph", "quorum_status", "--format", "json"))
	if len(status.Names) != size || !slices.Contains(status.Names, status.Leader) {
		lab.T.Fatalf("condition not established: no quorum of %d monitors: %+v", size, status)
	}
	lab.T.Logf("quorum %v, leader mon.%s", status.Names, status.Leader)
	return status.Leader
}

func requireAccepted(t *testing.T, r muteReply) {
	t.Helper()
	if !r.Answered || r.ExitCode != 0 {
		t.Fatalf("control not established: the mute was not accepted: %+v", r)
	}
}

// requireMuted requires that the mute of this alert is the only one and has an end.
func requireMuted(lab *harness.Lab, code string) {
	lab.T.Helper()
	health := harness.Decode[struct {
		Mutes []struct {
			Code string `json:"code"`
			TTL  string `json:"ttl"`
		} `json:"mutes"`
	}](lab.T, lab.Exec("ceph", "health", "detail", "--format", "json"))
	if len(health.Mutes) != 1 || health.Mutes[0].Code != code || health.Mutes[0].TTL == "" {
		lab.T.Fatalf("control not established: the mute of %s is not listed: %+v", code, health)
	}
}

// requireNoOtherEnd requires that each monitor runs or has aborted on the duration.
func requireNoOtherEnd(t *testing.T, mons map[string]monitor) {
	t.Helper()
	for name, m := range mons {
		if !m.abortedOnDuration() && (!m.Running || m.Abort != "") {
			t.Fatalf("mon.%s ended for another reason: %+v", name, m)
		}
	}
}
