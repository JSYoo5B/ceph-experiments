package stretch_election_stuck_after_return

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// grace is the time that a daemon has to stop.
var grace = 20 * time.Second

func stopMonitors(lab *harness.Lab, names ...string) {
	lab.T.Helper()
	eachMonitor(lab, names, func(mon *ceph.MonitorContainer) error { return mon.Stop(lab.Ctx, &grace) })
}

func startMonitors(lab *harness.Lab, names ...string) {
	lab.T.Helper()
	eachMonitor(lab, names, func(mon *ceph.MonitorContainer) error { return mon.Start(lab.Ctx) })
}

func eachMonitor(lab *harness.Lab, names []string, do func(*ceph.MonitorContainer) error) {
	lab.T.Helper()
	mons := slices.DeleteFunc(monitors(lab), func(mon *ceph.MonitorContainer) bool { return !slices.Contains(names, mon.DaemonName) })
	if len(mons) != len(names) {
		lab.T.Fatalf("found %d of the monitors %q", len(mons), names)
	}
	for _, mon := range mons {
		if err := do(mon); err != nil {
			lab.T.Fatal(err)
		}
	}
}

func monitors(lab *harness.Lab) []*ceph.MonitorContainer {
	lab.T.Helper()
	mons, err := lab.Cluster.Monitors(lab.Ctx)
	if err != nil || len(mons) != 5 {
		lab.T.Fatalf("got %d monitors, want 5: %v", len(mons), err)
	}
	return mons
}

// view is what one monitor says about the elections.
type view struct {
	Name   string `json:"name"`
	Rank   int    `json:"rank"`
	State  string `json:"state"`
	Epoch  int    `json:"election_epoch"`
	Quorum []int  `json:"quorum"`
}

// readViews asks each monitor over its own socket, which also works without a quorum. A
// monitor that does not answer has an empty state.
func readViews(lab *harness.Lab) []view {
	lab.T.Helper()
	var views []view
	for _, mon := range monitors(lab) {
		v := view{Name: mon.DaemonName}
		code, out, err := harness.ExecCombined(lab.Ctx, mon, "timeout", "10", "ceph", "daemon", "mon."+mon.DaemonName, "mon_status")
		if err == nil && code == 0 {
			if err := json.Unmarshal(out, &v); err != nil {
				lab.T.Fatalf("decode the status of mon.%s: %v: %s", mon.DaemonName, err, out)
			}
		}
		views = append(views, v)
	}
	return views
}

// complete tells whether all five monitors are in one quorum.
func complete(views []view) bool {
	for _, v := range views {
		if len(v.Quorum) != 5 || v.Epoch != views[0].Epoch || v.State != "leader" && v.State != "peon" {
			return false
		}
	}
	return true
}

// waitQuorum waits up to three minutes for a quorum of all monitors and tells whether there
// is one.
func waitQuorum(lab *harness.Lab) bool {
	lab.T.Helper()
	start, logged := time.Now(), time.Duration(0)
	for {
		views, elapsed := readViews(lab), time.Since(start).Round(time.Second)
		done := complete(views)
		if done || elapsed >= 3*time.Minute {
			lab.T.Logf("complete %t after %s: %+v", done, elapsed, views)
			return done
		}
		if elapsed-logged >= 30*time.Second {
			lab.T.Logf("after %s: %+v", elapsed, views)
			logged = elapsed
		}
		time.Sleep(2 * time.Second)
	}
}

// requireElections requires that no monitor has a quorum, and that all of them begin many
// elections within ten seconds. Each election raises the epoch.
func requireElections(lab *harness.Lab) {
	lab.T.Helper()
	before := readViews(lab)
	time.Sleep(10 * time.Second)
	after := readViews(lab)
	lab.T.Logf("elections: %+v, ten seconds later %+v", before, after)
	for i, v := range after {
		if v.State != "electing" || len(v.Quorum) != 0 || before[i].State != "electing" || v.Epoch-before[i].Epoch < 20 {
			lab.T.Fatalf("there is no complete quorum, but mon.%s does not hold one election after the other", v.Name)
		}
	}
}
