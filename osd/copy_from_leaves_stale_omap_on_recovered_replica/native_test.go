package copy_from_leaves_stale_omap_on_recovered_replica_test

import (
	_ "embed"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const pool = "tc-pool"

// writeObjects makes the sources and the targets of the copies.
//
//go:embed objects.py
var writeObjects string

// TestCopyWithoutReplicas reports whether replicas keep the old omap of an object that a
// copy overwrote while they were down.
func TestCopyWithoutReplicas(t *testing.T) {
	// Given three objects with 50 omap keys on three OSDs. One of them is overwritten by a
	// copy of an object without omap while all OSDs are up.
	lab := harness.Start(t)
	lab.Python(writeObjects, pool)
	for _, name := range []string{target, targetOmap, targetUp} {
		if n := countKeys(lab, name); n != oldKeys {
			t.Fatalf("condition not established: %s has %d omap keys", name, n)
		}
	}
	copyObject(lab, "source", targetUp)
	pg := waitGroup(t, lab, 3)

	// When both replicas are down during the copies to the others, and then recover.
	primary, replicas := pg.Acting[0], pg.Acting[1:]
	eachOSD(t, lab, replicas, false)
	waitGroup(t, lab, 1)
	copyObject(lab, "source", target)
	copyObject(lab, "source-omap", targetOmap)
	eachOSD(t, lab, replicas, true)
	waitGroup(t, lab, 3)
	lab.WaitClean(lab.Site)

	// Then a deep scrub finds the old omap on the replicas of an affected version. A replica
	// serves the objects after the stop of the primary.
	o := observation{Inconsistent: deepScrub(t, lab), Keys: map[string]int{}}
	eachOSD(t, lab, []int{primary}, false)
	waitGroup(t, lab, 2)
	for _, name := range []string{target, targetOmap, targetUp} {
		o.Keys[name] = countKeys(lab, name)
	}
	t.Logf("%+v", o)
	lab.Report(judge(o))
}

func copyObject(lab *harness.Lab, source, destination string) {
	lab.Exec("rados", "--pool", pool, "cp", source, destination)
}

func countKeys(lab *harness.Lab, name string) int {
	return len(strings.Fields(lab.Exec("rados", "--pool", pool, "listomapkeys", name)))
}

// eachOSD starts or stops these OSDs.
func eachOSD(t *testing.T, lab *harness.Lab, ids []int, start bool) {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	done := 0
	for _, osd := range osds {
		if !slices.Contains(ids, osd.ID) {
			continue
		}
		timeout := 20 * time.Second
		if start {
			err = osd.Start(lab.Ctx)
		} else {
			err = osd.Stop(lab.Ctx, &timeout)
		}
		if err != nil {
			t.Fatal(err)
		}
		done++
	}
	if done != len(ids) {
		t.Fatalf("found %d of the OSDs %v", done, ids)
	}
}

type group struct {
	ID        string `json:"pgid"`
	State     string `json:"state"`
	Acting    []int  `json:"acting"`
	DeepScrub string `json:"last_deep_scrub_stamp"`
}

func readGroup(t *testing.T, lab *harness.Lab) group {
	t.Helper()
	type list struct {
		Groups []group `json:"pg_stats"`
	}
	groups := harness.Decode[list](t, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Groups
	if len(groups) != 1 {
		t.Fatalf("the pool has %d placement groups", len(groups))
	}
	return groups[0]
}

// waitGroup waits until the placement group is active on this number of OSDs, and clean if
// that is all three.
func waitGroup(t *testing.T, lab *harness.Lab, osds int) group {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(time.Second) {
		g := readGroup(t, lab)
		if len(g.Acting) == osds && strings.HasPrefix(g.State, "active") && (osds < 3 || strings.HasPrefix(g.State, "active+clean")) {
			t.Logf("%+v", g)
			return g
		}
		if time.Now().After(deadline) {
			t.Fatalf("condition not established: the placement group on %d OSDs: %+v", osds, g)
		}
	}
}

// deepScrub waits for a deep scrub of the placement group and returns what it found. It asks
// only once, because another deep scrub would clear the result when it starts.
func deepScrub(t *testing.T, lab *harness.Lab) []inconsistency {
	t.Helper()
	before := readGroup(t, lab)
	lab.Exec("ceph", "pg", "deep-scrub", before.ID)
	for asked := time.Now(); readGroup(t, lab).DeepScrub == before.DeepScrub; time.Sleep(time.Second) {
		if time.Since(asked) > 3*time.Minute {
			t.Fatalf("condition not established: no deep scrub in three minutes: %+v", readGroup(t, lab))
		}
	}
	out := lab.Exec("rados", "list-inconsistent-obj", before.ID, "--format", "json")
	t.Logf("inconsistent objects: %s", out)
	return harness.Decode[struct {
		Inconsistent []inconsistency `json:"inconsistents"`
	}](t, out).Inconsistent
}
