package ok_to_stop_checks_only_last_osd

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// answer is the result of ceph osd ok-to-stop: whether the stop is safe, or refused as busy.
// Another result has neither.
type answer struct {
	Safe, Refused bool
	Output        string
}

// exitBusy is the exit status for EBUSY.
const exitBusy = 16

func parseAnswer(exit int, output string) answer {
	return answer{exit == 0, exit == exitBusy && strings.Contains(output, "EBUSY"), output}
}

func okToStop(lab *harness.Lab, osds ...int) answer {
	lab.T.Helper()
	args := []string{"ceph", "osd", "ok-to-stop"}
	for _, osd := range osds {
		args = append(args, strconv.Itoa(osd))
	}
	code, out, err := harness.ExecCombined(lab.Ctx, lab.Client, args...)
	if err != nil {
		lab.T.Fatal(err)
	}
	a := parseAnswer(code, strings.TrimSpace(string(out)))
	lab.T.Logf("osds %v: exit status %d: %s", osds, code, a.Output)
	return a
}

type placementGroup struct {
	State  string `json:"state"`
	Acting []int  `json:"acting"`
}

// readGroup returns the one placement group of the pool.
func readGroup(lab *harness.Lab, pool string) placementGroup {
	lab.T.Helper()
	groups := harness.Decode[struct {
		Groups []placementGroup `json:"pg_stats"`
	}](lab.T, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Groups
	if len(groups) != 1 {
		lab.T.Fatalf("the pool %s has %d placement groups", pool, len(groups))
	}
	return groups[0]
}

// actingSet returns the OSDs of the placement group, which must have this number of copies.
func actingSet(lab *harness.Lab, pool string, copies int) []int {
	lab.T.Helper()
	acting := readGroup(lab, pool).Acting
	if len(acting) != copies {
		lab.T.Fatalf("condition not established: the acting set is %v", acting)
	}
	lab.T.Logf("acting set of %s: %v", pool, acting)
	return acting
}

// waitCopies waits until the manager knows this number of copies for the pool, all of them
// active and clean.
func waitCopies(lab *harness.Lab, pool string, copies int) {
	lab.T.Helper()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(time.Second) {
		g := readGroup(lab, pool)
		if len(g.Acting) == copies && g.State == "active+clean" {
			return
		}
		if time.Now().After(deadline) {
			lab.T.Fatalf("condition not established: the placement group of %s: %+v", pool, g)
		}
	}
}

// waitInactive waits at most two minutes until the placement group is inactive.
func waitInactive(lab *harness.Lab, pool string) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (string, bool, error) {
		state := readGroup(lab, pool).State
		return state, !strings.Contains(state, "active") && strings.Contains(state, "peered"), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the placement group is %q after the stop: %v", last.Value, err)
	}
	lab.T.Logf("the placement group is %s after the stop", last.Value)
}

func stopOSDs(lab *harness.Lab, ids ...int) {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	stopped := 0
	for _, osd := range osds {
		for _, id := range ids {
			if osd.ID == id {
				timeout := 20 * time.Second
				if err := osd.Stop(lab.Ctx, &timeout); err != nil {
					lab.T.Fatal(err)
				}
				stopped++
			}
		}
	}
	if stopped != len(ids) {
		lab.T.Fatalf("stopped %d OSDs of %v", stopped, ids)
	}
}

func requireSafe(t *testing.T, a answer) {
	t.Helper()
	if !a.Safe {
		t.Fatalf("control not established: the stop of one OSD alone: %+v", a)
	}
}

func requireRefused(t *testing.T, a answer) {
	t.Helper()
	if !a.Refused {
		t.Fatalf("control not established: the stop of the last two OSDs is not refused: %+v", a)
	}
}
