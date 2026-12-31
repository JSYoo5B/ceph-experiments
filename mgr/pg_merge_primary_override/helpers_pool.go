package pg_merge_primary_override

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

var allPools = []string{targetPool, controlPool, eligiblePool}

// objectsPerPool is the number of objects that storeObjects writes into each pool.
const objectsPerPool = 16

// mergePool is a pool with its merge source, PG .1, and the parent, PG .0, that the source
// merges into.
type mergePool struct {
	*ceph.Pool
	Source, Parent ceph.PGID
	// counts are the PG counts at the start.
	counts poolCounts
	// override is nil for the pool without one.
	override *ceph.PGPrimaryOverrideHandle
}

// openPool returns the pool, which must have two PGs in every count.
func openPool(lab *harness.Lab, name string) *mergePool {
	lab.T.Helper()
	counts, ok := readMap(lab).Pools[name]
	if want := (poolCounts{ID: counts.ID, PGNum: mergeFrom, Target: mergeFrom, PGPNum: mergeFrom, Pending: mergeFrom}); !ok || counts != want {
		lab.T.Fatalf("condition not established: pool %s has the PG counts %+v, want %d in each", name, counts, mergeFrom)
	}
	pool, err := lab.Cluster.Pool(lab.Ctx, name)
	if err != nil {
		lab.T.Fatal(err)
	}
	return &mergePool{
		Pool: pool, counts: counts,
		Source: ceph.PGID(fmt.Sprintf("%d.%x", counts.ID, mergeFrom-1)), Parent: ceph.PGID(fmt.Sprintf("%d.0", counts.ID)),
	}
}

// overrideParent makes a member of the parent's acting set its primary that is
// the primary of neither the parent nor the source. The two primaries then
// differ, also once both PGs are placed alike for the merge, and the override
// stays valid. It returns the ID of the OSD.
func overrideParent(lab *harness.Lab, pool *mergePool) int {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	pgs, ready := readReports(lab, pool)
	acting := pgs[string(pool.Parent)].Acting
	sourcePrimary, parentPrimary, err := mergePrimaries(pgs, string(pool.Source), string(pool.Parent))
	if err != nil || !ready || len(pgs) != mergeFrom || len(acting) != 3 {
		lab.T.Fatalf("condition not established: pool %s does not report its two PGs active and clean with a primary, the parent on three OSDs (reports ready: %t): %+v: %v", pool.Name, ready, pgs, err)
	}
	choice := slices.IndexFunc(osds, func(osd *ceph.OSDContainer) bool {
		return slices.Contains(acting, osd.ID) && osd.ID != sourcePrimary && osd.ID != parentPrimary
	})
	if choice < 0 {
		lab.T.Fatalf("condition not established: no OSD of %s is the primary of neither %s (osd.%d) nor %s (osd.%d): %+v", pool.Parent, pool.Parent, parentPrimary, pool.Source, sourcePrimary, pgs)
	}
	handle, err := pool.OverridePGPrimary(lab.Ctx, ceph.PGPrimary{PG: pool.Parent, OSD: osds[choice], RaiseMinCompatClient: true})
	if handle != nil {
		pool.override = handle
		lab.T.Cleanup(func() {
			ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
			defer cancel()
			if err := handle.Restore(ctx); err != nil {
				lab.T.Errorf("restore the primary override of %s: %v", pool.Name, err)
			}
		})
	}
	if err != nil {
		lab.T.Fatal(err)
	}
	return osds[choice].ID
}

// restoreOverride removes the override. It does nothing if the test has done so before.
func restoreOverride(lab *harness.Lab, pool *mergePool) {
	lab.T.Helper()
	if err := pool.override.Restore(lab.Ctx); err != nil {
		lab.T.Fatalf("restore the primary override of %s: %v", pool.Name, err)
	}
}

func requireNoOverrides(lab *harness.Lab) {
	lab.T.Helper()
	if found := readMap(lab).Primaries; len(found) != 0 {
		lab.T.Fatalf("condition not established: the OSDMap already has primary overrides: %v", found)
	}
}

// requireOverrides requires that the two overrides of the plan are the only ones, and that
// the one of the target pool makes its OSD the primary of the parent and not of the source.
func requireOverrides(lab *harness.Lab, target *mergePool, plan mergePlan) {
	lab.T.Helper()
	current := readCheckedMap(lab, plan)
	if want := map[string]int{plan.Parent: plan.ParentOSD, plan.Control: plan.ControlOSD}; !maps.Equal(current.Primaries, want) {
		lab.T.Fatalf("condition not established: the OSDMap has the primary overrides %v, want %v", current.Primaries, want)
	}
	pgs, ready := readReports(lab, target)
	if sourcePrimary, parentPrimary, err := mergePrimaries(pgs, plan.Source, plan.Parent); err != nil || !ready || parentPrimary != plan.ParentOSD || sourcePrimary == plan.ParentOSD {
		lab.T.Fatalf("condition not established: the override does not make osd.%d the primary of %s only (reports ready: %t): %+v: %v", plan.ParentOSD, plan.Parent, ready, pgs, err)
	}
	lab.T.Logf("plan=%+v epoch=%d", plan, current.Epoch)
}

// requireRestored gives the overrides back and requires that none is left and that every pool
// still has its objects.
func requireRestored(lab *harness.Lab, plan mergePlan, overridden ...*mergePool) {
	lab.T.Helper()
	for _, pool := range overridden {
		restoreOverride(lab, pool)
	}
	if left := readCheckedMap(lab, plan).Primaries; len(left) != 0 {
		lab.T.Fatalf("the OSDMap keeps primary overrides after their restoration: %v", left)
	}
	lab.WaitClean(lab.Site)
	requireObjects(lab)
}

func setPGCount(lab *harness.Lab, pool *mergePool, count int) {
	lab.T.Helper()
	if err := pool.SetPGCount(lab.Ctx, count); err != nil {
		lab.T.Fatal(err)
	}
}

// waitPGCount waits up to five minutes until the pool has merged its PGs to this number.
func waitPGCount(lab *harness.Lab, pool *mergePool, count int) {
	lab.T.Helper()
	ctx, cancel := context.WithTimeout(lab.Ctx, 5*time.Minute)
	defer cancel()
	if err := pool.WaitForPGCount(ctx, count); err != nil {
		lab.T.Fatalf("pool %s did not merge without a primary override: %v", pool.Name, err)
	}
}

// storeObjects writes known content into every pool and reads it back.
func storeObjects(lab *harness.Lab) {
	lab.T.Helper()
	for _, pool := range allPools {
		lab.Exec("sh", "-ec", `for i in $(seq 1 "$2"); do printf '%s' "$1 object $i" | timeout 60 rados -p "$1" put "object-$i" -; done`, "sh", pool, fmt.Sprint(objectsPerPool))
	}
	requireObjects(lab)
}

// requireObjects requires that every object of every pool has the content that storeObjects
// wrote.
func requireObjects(lab *harness.Lab) {
	lab.T.Helper()
	for _, pool := range allPools {
		var want strings.Builder
		for i := 1; i <= objectsPerPool; i++ {
			fmt.Fprintf(&want, "%s object %d\n", pool, i)
		}
		got := lab.Exec("sh", "-ec", `for i in $(seq 1 "$2"); do timeout 60 rados -p "$1" get "object-$i" -; echo; done`, "sh", pool, fmt.Sprint(objectsPerPool))
		if got != strings.TrimSpace(want.String()) {
			lab.T.Fatalf("pool %s does not read back its content: %q", pool, got)
		}
	}
}
