package auth_caps_as_string_aborts_mon_test

import (
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// authAdd sends "auth add" through librados and prints the answer.
//
//go:embed auth_add.py
var authAdd string

// TestAuthCapsAsString reports whether an "auth add" command with its caps in
// one string aborts the monitor that receives it.
func TestAuthCapsAsString(t *testing.T) {
	// Given three monitors in quorum that create an entity from a list of caps.
	lab := harness.Start(t)
	requireQuorum(t, lab)
	requireEntityCreated(t, lab, "client.list", `["mon", "allow r"]`)

	// When the same command gives the caps as one string.
	reply := addEntity(t, lab, "client.string", `"mon 'allow r'"`)

	// Then an affected monitor aborts on the type of the argument, and a fixed
	// one refuses the command with EINVAL and stays in quorum.
	lab.Report(judge(reply, readMonitors(t, lab)))
}

// requireQuorum requires that all three monitors are in quorum.
func requireQuorum(t *testing.T, lab *harness.Lab) {
	t.Helper()
	status := harness.Decode[struct {
		Names []string `json:"quorum_names"`
	}](t, lab.Exec("ceph", "quorum_status", "--format", "json"))
	if len(status.Names) != 3 {
		t.Fatalf("no quorum of three monitors: %+v", status)
	}
}

// addEntity sends "auth add" for entity with caps, a JSON document.
func addEntity(t *testing.T, lab *harness.Lab, entity, caps string) addReply {
	t.Helper()
	reply := harness.Decode[addReply](t, lab.Python(authAdd, entity, caps))
	t.Logf("auth add %s with caps %s: %+v", entity, caps, reply)
	return reply
}

// requireEntityCreated requires that "auth add" with caps creates entity with
// read access to the monitors.
func requireEntityCreated(t *testing.T, lab *harness.Lab, entity, caps string) {
	t.Helper()
	if reply := addEntity(t, lab, entity, caps); !reply.Answered || reply.Code != 0 {
		t.Fatalf("%s was not created: %+v", entity, reply)
	}
	type user struct {
		Entity string            `json:"entity"`
		Caps   map[string]string `json:"caps"`
	}
	users := harness.Decode[[]user](t, lab.Exec("ceph", "auth", "get", entity, "--format", "json"))
	if !slices.ContainsFunc(users, func(u user) bool {
		return u.Entity == entity && len(u.Caps) == 1 && u.Caps["mon"] == "allow r"
	}) {
		t.Fatalf("%s does not have the caps %s: %+v", entity, caps, users)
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
