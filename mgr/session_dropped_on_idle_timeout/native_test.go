package session_dropped_on_idle_timeout_test

import (
	"errors"
	"fmt"
	"io"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	short, control = 0, 1
	watch          = 5 * time.Minute
)

// TestIdleTimeout reports whether an OSD closes its session with the manager as idle
// although it sends a report every five seconds.
func TestIdleTimeout(t *testing.T) {
	// Given two OSDs that log their reports. One closes a connection that is idle for a
	// minute, and the other keeps the default of 15 minutes. The option holds for new
	// connections, so both start again.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "osd", "debug_mgrc", "20")
	lab.Exec("ceph", "config", "set", "osd", "debug_ms", "1")
	lab.Exec("ceph", "config", "set", fmt.Sprintf("osd.%d", short), "ms_connection_idle_timeout", "60")
	restart(t, lab, short, control)
	lab.WaitClean(lab.Site)
	if v := lab.Exec("ceph", "config", "show", fmt.Sprintf("osd.%d", short), "ms_connection_idle_timeout"); v != "60" {
		t.Fatalf("condition not established: the timeout is %q", v)
	}
	manager := activeManager(t, lab)
	before := map[int]activity{short: read(t, lab, short, manager), control: read(t, lab, control, manager)}

	// When both only send reports for five minutes.
	time.Sleep(watch)
	seen := map[int]activity{}
	for _, id := range []int{short, control} {
		seen[id] = read(t, lab, id, manager).minus(before[id])
		t.Logf("osd.%d in %s: %+v", id, watch, seen[id])
	}
	if now := activeManager(t, lab); now != manager {
		t.Fatalf("condition not established: the manager changed from %s to %s", manager, now)
	}

	// Then an affected OSD with the short timeout closes its session and opens another, and
	// a fixed one keeps it.
	lab.Report(judge(seen[short], seen[control]))
}

// activeManager returns the first address of the active manager, as the logs show it.
func activeManager(t *testing.T, lab *harness.Lab) string {
	t.Helper()
	m := harness.Decode[struct {
		Addresses struct {
			List []struct {
				Type    string `json:"type"`
				Address string `json:"addr"`
				Nonce   uint64 `json:"nonce"`
			} `json:"addrvec"`
		} `json:"active_addrs"`
	}](t, lab.Exec("ceph", "mgr", "dump", "--format", "json"))
	if len(m.Addresses.List) == 0 {
		t.Fatal("the active manager has no address")
	}
	a := m.Addresses.List[0]
	return fmt.Sprintf("%s:%s/%d", a.Type, a.Address, a.Nonce)
}

func restart(t *testing.T, lab *harness.Lab, ids ...int) {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, osd := range osds {
		for _, id := range ids {
			if osd.ID != id {
				continue
			}
			timeout := 20 * time.Second
			if err := osd.Stop(lab.Ctx, &timeout); err != nil {
				t.Fatal(err)
			}
			if err := osd.Start(lab.Ctx); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// read reads the log of an OSD.
func read(t *testing.T, lab *harness.Lab, id int, manager string) activity {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, osd := range osds {
		if osd.ID != id {
			continue
		}
		logs, err := osd.Logs(lab.Ctx)
		if err != nil {
			t.Fatal(err)
		}
		log, err := io.ReadAll(logs)
		if err := errors.Join(err, logs.Close()); err != nil {
			t.Fatal(err)
		}
		return readActivity(string(log), manager)
	}
	t.Fatalf("there is no osd.%d", id)
	return activity{}
}
