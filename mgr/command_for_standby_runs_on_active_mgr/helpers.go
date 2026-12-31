package command_for_standby_runs_on_active_mgr

import (
	"context"
	_ "embed"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const standby = "tc-standby"

// askProgram asks a manager through librados.
//
//go:embed ask_manager.py
var askProgram string

// reply is the answer to a command, if there was one.
type reply struct {
	Answered bool `json:"answered"`
	Code     int  `json:"code"`
	// Daemon is the name in the answer, such as mgr.a.
	Daemon string `json:"daemon"`
}

// from tells whether the manager gave the answer.
func (r reply) from(manager string) bool {
	return r.Answered && r.Code == 0 && r.Daemon == "mgr."+manager
}

// ask sends a command to the named manager.
func ask(lab *harness.Lab, manager string) reply {
	lab.T.Helper()
	r := harness.Decode[reply](lab.T, lab.Python(askProgram, manager))
	lab.T.Logf("command for mgr.%s: %+v", manager, r)
	return r
}

// startStandby starts another manager in the client container. It goes to the background.
func startStandby(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `mkdir -p "/var/lib/ceph/mgr/ceph-$1"
ceph auth get-or-create "mgr.$1" mon 'allow profile mgr' osd 'allow *' mds 'allow *' -o "/var/lib/ceph/mgr/ceph-$1/keyring" >/dev/null
ceph-mgr -i "$1" </dev/null >/dev/null 2>&1`, "sh", standby)
}

// managers has the names of the managers in the map.
type managers struct {
	Active   string `json:"active_name"`
	Standbys []struct {
		Name string `json:"name"`
	} `json:"standbys"`
}

// ready tells whether the new manager is the only standby.
func (m managers) ready() bool {
	return m.Active != "" && m.Active != standby && len(m.Standbys) == 1 && m.Standbys[0].Name == standby
}

func readManagers(lab *harness.Lab) managers {
	lab.T.Helper()
	return harness.Decode[managers](lab.T, lab.Exec("ceph", "mgr", "dump", "--format", "json"))
}

// waitStandby waits for the new manager and returns the name of the active one.
func waitStandby(lab *harness.Lab) string {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (managers, bool, error) {
		m := readManagers(lab)
		return m, m.ready(), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the managers are %+v: %v", last.Value, err)
	}
	return last.Value.Active
}

// requireSameRoles requires that the standby did not become the active manager.
func requireSameRoles(lab *harness.Lab, active string) {
	lab.T.Helper()
	if m := readManagers(lab); m.Active != active || !m.ready() {
		lab.T.Fatalf("the managers changed their roles during the test: %+v", m)
	}
}
