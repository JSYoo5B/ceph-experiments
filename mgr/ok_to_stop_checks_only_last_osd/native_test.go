package ok_to_stop_checks_only_last_osd_test

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestOKToStop reports whether the check for a safe stop looks only at the last OSD of a
// placement group.
func TestOKToStop(t *testing.T) {
	// Given a placement group with three copies that needs two of them. The stop of one OSD
	// is safe.
	lab := harness.Start(t)
	// Only the pool of the test must limit the stop. The other one gets a copy on each OSD.
	lab.Exec("ceph", "osd", "pool", "set", ".mgr", "size", "4")
	lab.Exec("ceph", "osd", "pool", "set", ".mgr", "min_size", "2")
	waitCopies(t, lab, ".mgr", 4)
	lab.WaitClean(lab.Site)
	acting := placement(t, lab, "tc-pool").Acting
	if len(acting) != 3 {
		t.Fatalf("condition not established: the acting set is %v", acting)
	}
	for _, osd := range acting {
		if a := okToStop(t, lab, osd); !a.Safe {
			t.Fatalf("control not established: the stop of osd.%d alone: %+v", osd, a)
		}
	}

	// When the check is asked for the first two OSDs and for the last two. The first two are
	// then stopped.
	o := observation{First: okToStop(t, lab, acting[0], acting[1]), Last: okToStop(t, lab, acting[1], acting[2])}
	stop(t, lab, acting[:2])
	o.State = waitInactive(t, lab)
	t.Logf("acting set %v: %+v", acting, o)

	// Then an affected manager calls the first stop safe, and the others refuse both.
	lab.Report(judge(o))
}

type group struct {
	State  string `json:"state"`
	Acting []int  `json:"acting"`
}

// waitCopies waits until the manager knows this number of copies for the pool, all of them
// active and clean.
func waitCopies(t *testing.T, lab *harness.Lab, pool string, copies int) {
	t.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		g := placement(t, lab, pool)
		if len(g.Acting) == copies && g.State == "active+clean" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("condition not established: the placement group of %s: %+v", pool, g)
		}
	}
}

// placement returns the one placement group of the pool.
func placement(t *testing.T, lab *harness.Lab, pool string) group {
	t.Helper()
	type list struct {
		Groups []group `json:"pg_stats"`
	}
	groups := harness.Decode[list](t, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Groups
	if len(groups) != 1 {
		t.Fatalf("the pool %s has %d placement groups", pool, len(groups))
	}
	return groups[0]
}

func okToStop(t *testing.T, lab *harness.Lab, osds ...int) answer {
	t.Helper()
	args := []string{"ceph", "osd", "ok-to-stop"}
	for _, osd := range osds {
		args = append(args, strconv.Itoa(osd))
	}
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, args...)
	if err != nil {
		t.Fatal(err)
	}
	a := parseAnswer(code, strings.TrimSpace(string(out)))
	t.Logf("osds %v: exit status %d: %s", osds, code, a.Output)
	return a
}

func stop(t *testing.T, lab *harness.Lab, ids []int) {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	stopped := 0
	for _, osd := range osds {
		for _, id := range ids {
			if osd.ID == id {
				timeout := 20 * time.Second
				if err := osd.Stop(lab.Ctx, &timeout); err != nil {
					t.Fatal(err)
				}
				stopped++
			}
		}
	}
	if stopped != len(ids) {
		t.Fatalf("stopped %d OSDs of %v", stopped, ids)
	}
}

// waitInactive waits at most two minutes until the placement group is inactive, and returns
// its state.
func waitInactive(t *testing.T, lab *harness.Lab) string {
	t.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (string, bool, error) {
		state := placement(t, lab, "tc-pool").State
		return state, !strings.Contains(state, "active") && strings.Contains(state, "peered"), nil
	})
	if err != nil {
		t.Logf("the placement group did not become inactive: %v", err)
	}
	return last.Value
}
