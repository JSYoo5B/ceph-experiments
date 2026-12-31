package auth_caps_as_string_aborts_mon

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// badType is the exception of a command argument that has another type.
const badType = "ceph::common::bad_cmd_get"

// authAddProgram sends "auth add" through librados, because the ceph command always sends the
// caps as a list.
//
//go:embed send_auth_add.py
var authAddProgram string

// addReply is the answer to "auth add", if there was one.
type addReply struct {
	Answered bool   `json:"answered"`
	Code     int    `json:"code"`
	Message  string `json:"message"`
}

// refusedForCaps reports whether the answer is EINVAL and names the caps.
func (r addReply) refusedForCaps() bool {
	return r.Answered && r.Code == -22 && strings.Contains(r.Message, "caps")
}

// monitor is what a monitor showed after the command.
type monitor struct {
	Name    string
	Running bool
	// Quorum is the number of monitors that a running one sees in quorum.
	Quorum int
	// Abort is the exception that ended the monitor, if its log shows one.
	Abort string
}

func (m monitor) abortedOnType() bool { return !m.Running && m.Abort == badType }

func (m monitor) inQuorumOfThree() bool { return m.Running && m.Abort == "" && m.Quorum == 3 }

func count(mons []monitor, matches func(monitor) bool) int {
	n := 0
	for _, m := range mons {
		if matches(m) {
			n++
		}
	}
	return n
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

// authAdd sends "auth add" for the entity with caps, a JSON document. The command gets 45
// seconds for an answer.
func authAdd(lab *harness.Lab, entity, caps string) addReply {
	lab.T.Helper()
	reply := harness.Decode[addReply](lab.T, lab.Python(authAddProgram, entity, caps))
	lab.T.Logf("auth add %s with caps %s: %+v", entity, caps, reply)
	return reply
}

// readMonitors reads the state and the log of the three monitors. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(lab *harness.Lab) []monitor {
	lab.T.Helper()
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil || len(containers) != 3 {
		lab.T.Fatalf("got %d monitors, want 3: %v", len(containers), err)
	}
	var mons []monitor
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
		mon := monitor{Name: m.DaemonName, Running: state.Running, Abort: abortCause(string(log))}
		if mon.Running {
			// The admin socket answers without a quorum.
			raw, err := m.AdminSocket(lab.Ctx, "mon_status")
			if err != nil {
				lab.T.Fatalf("mon.%s: %v", mon.Name, err)
			}
			var status struct {
				Quorum []int `json:"quorum"`
			}
			if err := json.Unmarshal(raw, &status); err != nil {
				lab.T.Fatalf("mon.%s: %v", mon.Name, err)
			}
			mon.Quorum = len(status.Quorum)
		}
		lab.T.Logf("monitor %+v, exit code %d", mon, state.ExitCode)
		mons = append(mons, mon)
	}
	return mons
}

func requireQuorum(lab *harness.Lab, size int) {
	lab.T.Helper()
	status := harness.Decode[struct {
		Names []string `json:"quorum_names"`
	}](lab.T, lab.Exec("ceph", "quorum_status", "--format", "json"))
	if len(status.Names) != size {
		lab.T.Fatalf("condition not established: no quorum of %d monitors: %+v", size, status)
	}
}

func requireAccepted(t *testing.T, r addReply) {
	t.Helper()
	if !r.Answered || r.Code != 0 {
		t.Fatalf("control not established: the entity was not created: %+v", r)
	}
}

// requireCaps requires that the entity has only these caps, for one service.
func requireCaps(lab *harness.Lab, entity, service, caps string) {
	lab.T.Helper()
	type user struct {
		Entity string            `json:"entity"`
		Caps   map[string]string `json:"caps"`
	}
	users := harness.Decode[[]user](lab.T, lab.Exec("ceph", "auth", "get", entity, "--format", "json"))
	if !slices.ContainsFunc(users, func(u user) bool {
		return u.Entity == entity && len(u.Caps) == 1 && u.Caps[service] == caps
	}) {
		lab.T.Fatalf("control not established: %s does not have the caps %s %s: %+v", entity, service, caps, users)
	}
}

// requireNoOtherEnd requires that each monitor runs or has aborted on the type of an argument.
func requireNoOtherEnd(t *testing.T, mons []monitor) {
	t.Helper()
	for _, m := range mons {
		if !m.abortedOnType() && (!m.Running || m.Abort != "") {
			t.Fatalf("mon.%s ended for another reason: %+v", m.Name, m)
		}
	}
}
