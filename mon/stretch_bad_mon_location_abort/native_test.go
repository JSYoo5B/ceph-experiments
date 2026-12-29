package stretch_bad_mon_location_abort_test

import (
	"errors"
	"io"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// The OSDs of a stretch cluster need a rule that puts two copies into each
// datacenter. A command cannot make one, so the test edits the CRUSH map.
const addRule = `set -e
cd "$(mktemp -d)"
ceph osd getcrushmap -o map
crushtool -d map -o text
cat >> text <<'EOF'
rule tc-stretch {
	id 10
	type replicated
	step take tc-dc1
	step chooseleaf firstn 2 type host
	step emit
	step take tc-dc2
	step chooseleaf firstn 2 type host
	step emit
}
EOF
crushtool -c text -o map
ceph osd setcrushmap -i map
`

// TestUnknownMonLocation reports whether a new monitor with an unknown datacenter
// aborts the monitors of a stretch cluster.
func TestUnknownMonLocation(t *testing.T) {
	// Given a cluster in stretch mode, to which a monitor in one of its
	// datacenters can be added. The new monitors never start.
	lab := harness.Start(t)
	enableStretchMode(t, lab)
	if r := run(t, lab, "ceph", "mon", "add", "tc-known", "192.0.2.1", "datacenter=tc-dc1"); r != succeeded {
		t.Fatalf("control not established: a new monitor in a known datacenter: %+v", r)
	}
	if r, mons := settle(t, lab); r != succeeded || len(judgeRunning(mons)) > 0 {
		t.Fatalf("control not established: the cluster after it: %+v, %+v", r, mons)
	}

	// When a monitor is added with a datacenter that CRUSH does not have.
	added := run(t, lab, "ceph", "mon", "add", "tc-unknown", "192.0.2.2", "datacenter=tc-nosuch")

	// Then the leaders of an affected version abort one after the other, because
	// they look the name up, and fixed ones ignore it and answer.
	status, mons := settle(t, lab)
	lab.Report(judge(added, status, mons))
}

// enableStretchMode puts the OSDs and monitors into their datacenters and enables
// stretch mode.
func enableStretchMode(t *testing.T, lab *harness.Lab) {
	t.Helper()
	tree := harness.Decode[struct {
		Nodes []struct {
			Name string `json:"name"`
			Type string `json:"type"`
		} `json:"nodes"`
	}](t, lab.Exec("ceph", "osd", "tree", "--format", "json"))
	var hosts []string
	for _, node := range tree.Nodes {
		if node.Type == "host" {
			hosts = append(hosts, node.Name)
		}
	}
	mons := harness.Decode[struct {
		Names []string `json:"quorum_names"`
	}](t, lab.Exec("ceph", "quorum_status", "--format", "json")).Names
	if len(hosts) != 4 || len(mons) != 5 {
		t.Fatalf("got %d CRUSH hosts and %d monitors in quorum, want 4 and 5", len(hosts), len(mons))
	}
	for i, datacenter := range []string{"tc-dc1", "tc-dc2"} {
		lab.Exec("ceph", "osd", "crush", "add-bucket", datacenter, "datacenter", "root=default")
		for _, host := range hosts[2*i : 2*i+2] {
			lab.Exec("ceph", "osd", "crush", "move", host, "datacenter="+datacenter)
		}
		for _, mon := range mons[2*i : 2*i+2] {
			lab.Exec("ceph", "mon", "set_location", mon, "datacenter="+datacenter)
		}
	}
	lab.Exec("ceph", "mon", "set_location", mons[4], "datacenter=tc-dc3")
	lab.Exec("bash", "-c", addRule)
	lab.Exec("ceph", "mon", "set", "election_strategy", "connectivity")
	lab.Exec("ceph", "mon", "enable_stretch_mode", mons[4], "tc-stretch", "datacenter")
	enabled := harness.Decode[struct {
		Enabled bool `json:"stretch_mode"`
	}](t, lab.Exec("ceph", "mon", "dump", "--format", "json")).Enabled
	if !enabled {
		t.Fatal("condition not established: the monitor map is not in stretch mode")
	}
	lab.WaitClean(lab.Site)
}

// settle waits 90 seconds for the elections that follow a new monitor, or until two
// monitors ended, and returns the answer to "ceph status" and the states of the
// monitors. The map then has seven monitors, of which five run, so the quorum of
// four is lost with the second one. The others can still answer for a moment after
// this, so the question waits another 30 seconds.
func settle(t *testing.T, lab *harness.Lab) (reply, []monitor) {
	t.Helper()
	for deadline := time.Now().Add(90 * time.Second); time.Now().Before(deadline); time.Sleep(time.Second) {
		if ended(t, lab) >= 2 {
			time.Sleep(30 * time.Second)
			break
		}
	}
	return run(t, lab, "ceph", "status"), readMonitors(t, lab)
}

// ended counts the monitors whose container stopped.
func ended(t *testing.T, lab *harness.Lab) int {
	t.Helper()
	containers, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, m := range containers {
		state, err := m.State(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !state.Running {
			n++
		}
	}
	return n
}

// run runs a command that may lose its monitor. A client sends it again to the
// next one and gets no answer once the quorum is lost.
func run(t *testing.T, lab *harness.Lab, args ...string) reply {
	t.Helper()
	result, err := lab.Cluster.RunNativeCommand(lab.Ctx, lab.Client, ceph.NativeCommand{
		Argv: args, Timeout: 45 * time.Second, MaxStdout: 64 << 10, MaxStderr: 16 << 10, Label: args[1],
	})
	if err != nil && !(result.TimedOut && errors.Is(err, ceph.ErrNativeCommandIncomplete)) {
		t.Fatalf("%q: %v", args, err)
	}
	r := reply{Answered: !result.TimedOut, ExitCode: result.ExitCode}
	t.Logf("%q: %+v %s", args, r, result.Stderr)
	return r
}

// readMonitors reads the state and the log of every monitor. ceph-mon is the
// first process of its container, so the container stops with it.
func readMonitors(t *testing.T, lab *harness.Lab) []monitor {
	t.Helper()
	// An aborting monitor can need a moment to end after its report.
	time.Sleep(5 * time.Second)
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
		mon := monitor{Running: state.Running, Crash: crashReport(string(log))}
		t.Logf("mon.%s: %+v", m.DaemonName, mon)
		mons = append(mons, mon)
	}
	return mons
}
