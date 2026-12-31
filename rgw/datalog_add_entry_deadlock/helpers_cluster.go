package datalog_add_entry_deadlock

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
	"github.com/JSYoo5B/ceph-testcontainers-go/fault"
)

// The pools of the first zone. The gateway creates those of the index and the data at their
// first use.
const (
	logPool   = "first.rgw.log"
	indexPool = "first.rgw.buckets.index"
	dataPool  = "first.rgw.buckets.data"
)

// separateLogs puts the pool of the logs on one OSD of the first cluster and every other
// pool on the other one. It returns the first and keeps both up.
func separateLogs(lab *harness.Lab) *ceph.OSDContainer {
	lab.T.Helper()
	first := lab.On("first")
	osds, err := first.Cluster.OSDs(lab.Ctx)
	if err != nil || len(osds) != 2 {
		lab.T.Fatalf("got %d OSDs, want 2: %v", len(osds), err)
	}
	for i, class := range []string{"tc-logs", "tc-other"} {
		name := fmt.Sprintf("osd.%d", osds[i].ID)
		lab.ExecIn(first.Client, "ceph", "osd", "crush", "rm-device-class", name)
		lab.ExecIn(first.Client, "ceph", "osd", "crush", "set-device-class", class, name)
		lab.ExecIn(first.Client, "ceph", "osd", "crush", "rule", "create-replicated", class, "default", "osd", class)
	}
	for _, pool := range strings.Fields(lab.ExecIn(first.Client, "ceph", "osd", "pool", "ls")) {
		lab.ExecIn(first.Client, "ceph", "osd", "pool", "set", pool, "crush_rule", ruleOf(pool))
	}
	lab.WaitClean(first)
	requireLogsSeparate(lab)
	lab.ExecIn(first.Client, "ceph", "osd", "set", "noout")
	lab.ExecIn(first.Client, "ceph", "osd", "set", "nodown")
	return osds[0]
}

func ruleOf(pool string) string {
	if pool == logPool {
		return "tc-logs"
	}
	return "tc-other"
}

// requireLogsSeparate requires that the pool of the logs, and no other one, uses the OSD of
// the logs. A pool that the gateway has created since then has the default rule, which uses
// both.
func requireLogsSeparate(lab *harness.Lab) {
	lab.T.Helper()
	client := lab.On("first").Client
	rules := map[string]int{}
	for _, name := range []string{"tc-logs", "tc-other"} {
		rules[name] = harness.Decode[struct {
			ID int `json:"rule_id"`
		}](lab.T, lab.ExecIn(client, "ceph", "osd", "crush", "rule", "dump", name, "--format", "json")).ID
	}
	found := map[string]bool{}
	for _, pool := range harness.Decode[[]struct {
		Name string `json:"pool_name"`
		Rule int    `json:"crush_rule"`
	}](lab.T, lab.ExecIn(client, "ceph", "osd", "pool", "ls", "detail", "--format", "json")) {
		if want := ruleOf(pool.Name); pool.Rule != rules[want] {
			lab.T.Fatalf("condition not established: the pool %s has the rule %d, want %s", pool.Name, pool.Rule, want)
		}
		found[pool.Name] = true
	}
	for _, name := range []string{logPool, indexPool, dataPool} {
		if !found[name] {
			lab.T.Fatalf("condition not established: there is no pool %s", name)
		}
	}
}

// pauseOSD freezes an OSD of the first cluster and returns the function that lets it go on.
func pauseOSD(lab *harness.Lab, osd *ceph.OSDContainer) (resume func()) {
	lab.T.Helper()
	pause, err := fault.Pause(lab.Ctx, lab.On("first").Cluster, osd.Container)
	if err != nil {
		lab.T.Fatal(err)
	}
	return func() {
		lab.T.Helper()
		if err := pause.Resume(lab.Ctx); err != nil {
			lab.T.Fatal(err)
		}
	}
}

// requireLogsWritable requires that the OSD that was paused does a write again.
func requireLogsWritable(lab *harness.Lab) {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, time.Minute)
	defer cancel()
	code, out, err := harness.ExecCombined(ctx, lab.On("first").Client, "timeout", "30", "rados", "--pool", logPool, "put", "tc-probe", "/etc/hostname")
	if err != nil || code != 0 {
		lab.T.Fatalf("condition not established: a write to %s after the pause: exit status %d, %v: %s", logPool, code, err, out)
	}
}

func requireGatewayRunning(lab *harness.Lab) {
	lab.T.Helper()
	state, err := lab.Zone("first").Gateway.State(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	if !state.Running {
		lab.T.Fatalf("condition not established: the gateway has ended with exit status %d", state.ExitCode)
	}
}
