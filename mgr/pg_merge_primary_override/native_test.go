package pg_merge_primary_override_test

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

// The pools of setup.json: the pool whose PG count is reduced with a primary
// override on its merge target, the pool that keeps its PG count and its
// override, and the pool whose PG count is reduced without an override.
const (
	mergeTargetPool   = "tc-merge-target"
	mergeControlPool  = "tc-merge-control"
	mergeEligiblePool = "tc-merge-eligible"
	mergeObjects      = 16
)

var mergePools = []string{mergeTargetPool, mergeControlPool, mergeEligiblePool}

// TestPGMergeWithPrimaryOverride reports whether a primary override on the
// merge target keeps the manager from merging the two PGs of a pool.
func TestPGMergeWithPrimaryOverride(t *testing.T) {
	// Given pools of two clean PGs. In the target pool and the control pool
	// a primary override makes the primary of PG .0 differ from that of .1.
	lab := harness.Start(t)
	c := newMergeCase(t, lab)
	plan := c.overridePrimaries(t)

	// When the PG count of the target pool drops to one, and so does that of
	// the eligible pool, which has no override and finishes its merge.
	c.reduce(t, mergeEligiblePool, mergeTargetPool)
	c.waitMerged(t, mergeEligiblePool)

	// Then an affected manager leaves the target pool unmerged until the test
	// removes the override, and a fixed one removes it and merges the pool.
	outcome := c.observeTarget(t, plan)
	c.requireRestored(t)
	lab.Report(judgeMerge(plan, outcome))
}

// mergeCase is the cluster with its pools.
type mergeCase struct {
	lab   *harness.Lab
	pools map[string]*mergePool
	// control are the PG counts that the control pool must keep.
	control poolCounts
}

// mergePool is one pool with its merge source and the parent that the source
// merges into.
type mergePool struct {
	*ceph.Pool
	Source, Parent ceph.PGID
	// override is nil for the pool without one.
	override *ceph.PGPrimaryOverrideHandle
}

// newMergeCase fills the pools and requires that each has two PGs and that the
// cluster has no primary override.
func newMergeCase(t *testing.T, lab *harness.Lab) *mergeCase {
	t.Helper()
	c := &mergeCase{lab: lab, pools: map[string]*mergePool{}}
	c.storeObjects(t)
	before := c.osdMap(t)
	if len(before.Primaries) != 0 {
		t.Fatalf("condition not established: the OSDMap already has primary overrides: %v", before.Primaries)
	}
	for _, name := range mergePools {
		counts, ok := before.Pools[name]
		if want := (poolCounts{ID: counts.ID, PGNum: mergeFrom, Target: mergeFrom, PGPNum: mergeFrom, Pending: mergeFrom}); !ok || counts != want {
			t.Fatalf("condition not established: pool %s has the PG counts %+v, want %d in each", name, counts, mergeFrom)
		}
		pool, err := lab.Cluster.Pool(lab.Ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		c.pools[name] = &mergePool{Pool: pool,
			Source: ceph.PGID(fmt.Sprintf("%d.%x", counts.ID, mergeFrom-1)), Parent: ceph.PGID(fmt.Sprintf("%d.0", counts.ID))}
	}
	c.control = before.Pools[mergeControlPool]
	return c
}

// overridePrimaries sets one override in the target pool and one in the control
// pool and requires that they are the only ones and in effect.
func (c *mergeCase) overridePrimaries(t *testing.T) mergePlan {
	t.Helper()
	target, control := c.pools[mergeTargetPool], c.pools[mergeControlPool]
	plan := mergePlan{
		Source: string(target.Source), Parent: string(target.Parent), ParentOSD: c.overrideParent(t, target),
		Control: string(control.Parent), ControlOSD: c.overrideParent(t, control),
	}
	overridden := c.checkedMap(t)
	if want := map[string]int{plan.Parent: plan.ParentOSD, plan.Control: plan.ControlOSD}; !maps.Equal(overridden.Primaries, want) {
		t.Fatalf("condition not established: the OSDMap has the primary overrides %v, want %v", overridden.Primaries, want)
	}
	pgs, ready := c.reports(t, target)
	if sourcePrimary, parentPrimary, err := mergePrimaries(pgs, plan.Source, plan.Parent); err != nil || !ready || parentPrimary != plan.ParentOSD || sourcePrimary == plan.ParentOSD {
		t.Fatalf("condition not established: the override does not make osd.%d the primary of %s only (reports ready: %t): %+v: %v", plan.ParentOSD, plan.Parent, ready, pgs, err)
	}
	t.Logf("plan=%+v epoch=%d", plan, overridden.Epoch)
	return plan
}

// overrideParent makes a member of the parent's acting set its primary that is
// the primary of neither the parent nor the source. The two primaries then
// differ, also once both PGs are placed alike for the merge, and the override
// stays valid. It returns the ID of the OSD.
func (c *mergeCase) overrideParent(t *testing.T, pool *mergePool) int {
	t.Helper()
	osds, err := c.lab.Cluster.OSDs(c.lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	pgs, ready := c.reports(t, pool)
	acting := pgs[string(pool.Parent)].Acting
	sourcePrimary, parentPrimary, err := mergePrimaries(pgs, string(pool.Source), string(pool.Parent))
	if err != nil || !ready || len(pgs) != mergeFrom || len(acting) != 3 {
		t.Fatalf("condition not established: pool %s does not report its two PGs active and clean with a primary, the parent on three OSDs (reports ready: %t): %+v: %v", pool.Name, ready, pgs, err)
	}
	choice := slices.IndexFunc(osds, func(osd *ceph.OSDContainer) bool {
		return slices.Contains(acting, osd.ID) && osd.ID != sourcePrimary && osd.ID != parentPrimary
	})
	if choice < 0 {
		t.Fatalf("condition not established: no OSD of %s is the primary of neither %s (osd.%d) nor %s (osd.%d): %+v", pool.Parent, pool.Parent, parentPrimary, pool.Source, sourcePrimary, pgs)
	}
	handle, err := pool.OverridePGPrimary(c.lab.Ctx, ceph.PGPrimary{PG: pool.Parent, OSD: osds[choice], RaiseMinCompatClient: true})
	if handle != nil {
		pool.override = handle
		t.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := handle.Restore(ctx); err != nil {
				t.Errorf("restore the primary override of %s: %v", pool.Name, err)
			}
		})
	}
	if err != nil {
		t.Fatal(err)
	}
	return osds[choice].ID
}

// reduce asks for one PG in each of the pools.
func (c *mergeCase) reduce(t *testing.T, pools ...string) {
	t.Helper()
	for _, name := range pools {
		if err := c.pools[name].SetPGCount(c.lab.Ctx, mergeTo); err != nil {
			t.Fatal(err)
		}
	}
}

func (c *mergeCase) waitMerged(t *testing.T, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(c.lab.Ctx, 5*time.Minute)
	defer cancel()
	if err := c.pools[name].WaitForPGCount(ctx, mergeTo); err != nil {
		t.Fatalf("pool %s did not merge without a primary override: %v", name, err)
	}
}

// observeTarget samples the target pool until it has merged, has been blocked
// for the hold or the limit has passed, before anything is restored. A pool that
// stayed blocked then gets its override removed and must merge, so that the
// judgement can tell a merge that waited for the override from one that does
// not happen at all.
func (c *mergeCase) observeTarget(t *testing.T, plan mergePlan) mergeOutcome {
	t.Helper()
	var got mergeOutcome
	for started := time.Now(); ; {
		next := c.sample(t)
		next.At = time.Since(started)
		got.Held = append(got.Held, next)
		state, err := plan.state(next)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := plan.hold(got.Held); state == mergeMerged || err == nil || next.At >= mergeLimit {
			break
		}
		select {
		case <-c.lab.Ctx.Done():
			t.Fatal(c.lab.Ctx.Err())
		case <-time.After(5 * time.Second):
		}
	}
	c.requireBytes(t)
	held, _, err := plan.hold(got.Held)
	if err != nil {
		t.Fatal(err)
	}
	if held == mergeBlocked {
		if err := c.pools[mergeTargetPool].override.Restore(c.lab.Ctx); err != nil {
			t.Fatal(err)
		}
		c.waitMerged(t, mergeTargetPool)
		c.lab.WaitClean(c.lab.Site)
		after := c.sample(t)
		got.AfterRemoval = &after
	}
	return got
}

// requireRestored gives the overrides back and requires that none is left and
// that every pool still has its bytes.
func (c *mergeCase) requireRestored(t *testing.T) {
	t.Helper()
	for _, name := range []string{mergeTargetPool, mergeControlPool} {
		if err := c.pools[name].override.Restore(c.lab.Ctx); err != nil {
			t.Fatalf("restore the primary override of %s: %v", name, err)
		}
	}
	if left := c.checkedMap(t).Primaries; len(left) != 0 {
		t.Fatalf("the OSDMap keeps primary overrides after their restoration: %v", left)
	}
	c.lab.WaitClean(c.lab.Site)
	c.requireBytes(t)
}

func (c *mergeCase) osdMap(t *testing.T) mergeMap {
	t.Helper()
	dump, err := c.lab.Cluster.Ceph(c.lab.Ctx, "osd", "dump", "--format", "json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := parseMergeMap(dump)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// checkedMap is osdMap with the requirement that the control pool is as it was.
func (c *mergeCase) checkedMap(t *testing.T) mergeMap {
	t.Helper()
	current := c.osdMap(t)
	if err := checkControl(current, c.control); err != nil {
		t.Fatal(err)
	}
	return current
}

// reports returns the PGs that the manager reports for pool, and whether it
// says that it has their reports.
func (c *mergeCase) reports(t *testing.T, pool *mergePool) (map[string]pgReport, bool) {
	t.Helper()
	snapshot, err := pool.PGs(c.lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]pgReport{}
	for _, pg := range snapshot.PGs {
		got[string(pg.PGID)] = pgReport{State: pg.State, Primary: pg.ActingPrimary, Acting: pg.Acting}
	}
	return got, snapshot.PGReady
}

// sample observes the target pool once.
func (c *mergeCase) sample(t *testing.T) mergeSample {
	t.Helper()
	current := c.checkedMap(t)
	counts, ok := current.Pools[mergeTargetPool]
	if !ok {
		t.Fatalf("the OSDMap has no pool %s", mergeTargetPool)
	}
	got := mergeSample{Epoch: current.Epoch, Counts: counts, Primaries: current.Primaries}
	got.PGs, got.Ready = c.reports(t, c.pools[mergeTargetPool])
	t.Logf("sample epoch=%d counts=%+v primaries=%v ready=%t pgs=%+v", got.Epoch, got.Counts, got.Primaries, got.Ready, got.PGs)
	return got
}

// storeObjects writes known bytes into every pool and reads them back.
func (c *mergeCase) storeObjects(t *testing.T) {
	t.Helper()
	for _, pool := range mergePools {
		c.lab.Exec("sh", "-ec", `for i in $(seq 1 "$2"); do printf '%s' "$1 object $i" | timeout 60 rados -p "$1" put "object-$i" -; done`, "sh", pool, fmt.Sprint(mergeObjects))
	}
	c.requireBytes(t)
}

// requireBytes requires that every object of every pool reads back the bytes
// that storeObjects stored in it.
func (c *mergeCase) requireBytes(t *testing.T) {
	t.Helper()
	for _, pool := range mergePools {
		var want strings.Builder
		for i := 1; i <= mergeObjects; i++ {
			fmt.Fprintf(&want, "%s object %d\n", pool, i)
		}
		got := c.lab.Exec("sh", "-ec", `for i in $(seq 1 "$2"); do timeout 60 rados -p "$1" get "object-$i" -; echo; done`, "sh", pool, fmt.Sprint(mergeObjects))
		if got != strings.TrimSpace(want.String()) {
			t.Fatalf("pool %s does not read back its bytes: %q", pool, got)
		}
	}
}
