package pg_merge_primary_override

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// poolCounts are the PG counts of one pool in the OSDMap: the current count
// and its target, the placement count, and the count the pool is merging
// towards (equal to the current count while no merge is under way).
type poolCounts struct {
	ID      int64
	PGNum   int
	Target  int
	PGPNum  int
	Pending int
}

// mergeMap is what a decision reads from one OSDMap: the PG counts of every
// pool by name and every primary override (pg-upmap-primary entry) by PG.
type mergeMap struct {
	Epoch     int
	Pools     map[string]poolCounts
	Primaries map[string]int
}

// parseMergeMap reads an "osd dump" report. The report must carry its epoch,
// its pool list and its list of primary overrides, which may be empty but
// not absent or null, every count of every pool, and the PG and the OSD of
// every override. OSD 0 is an OSD; a missing or null one, a negative one and
// the placeholder of a missing OSD are not.
func parseMergeMap(dump []byte) (mergeMap, error) {
	var raw struct {
		Epoch *int `json:"epoch"`
		Pools *[]struct {
			Name    *string `json:"pool_name"`
			ID      *int64  `json:"pool"`
			PGNum   *int    `json:"pg_num"`
			Target  *int    `json:"pg_num_target"`
			PGPNum  *int    `json:"pg_placement_num"`
			Pending *int    `json:"pg_num_pending"`
		} `json:"pools"`
		Primaries *[]struct {
			PG  *string `json:"pgid"`
			OSD *int    `json:"primary_osd"`
		} `json:"pg_upmap_primaries"`
	}
	if err := json.Unmarshal(dump, &raw); err != nil {
		return mergeMap{}, fmt.Errorf("osd dump: %w", err)
	}
	if raw.Epoch == nil || raw.Pools == nil || raw.Primaries == nil {
		return mergeMap{}, fmt.Errorf("osd dump: the epoch, the pool list or the list of primary overrides is missing")
	}
	got := mergeMap{Epoch: *raw.Epoch, Pools: map[string]poolCounts{}, Primaries: map[string]int{}}
	for _, pool := range *raw.Pools {
		if pool.Name == nil || *pool.Name == "" || pool.ID == nil || pool.PGNum == nil || pool.Target == nil || pool.PGPNum == nil || pool.Pending == nil {
			return mergeMap{}, fmt.Errorf("osd dump: a pool lacks its name, its ID or a PG count")
		}
		if _, twice := got.Pools[*pool.Name]; twice {
			return mergeMap{}, fmt.Errorf("osd dump: two pools named %s", *pool.Name)
		}
		got.Pools[*pool.Name] = poolCounts{ID: *pool.ID, PGNum: *pool.PGNum, Target: *pool.Target, PGPNum: *pool.PGPNum, Pending: *pool.Pending}
	}
	for _, entry := range *raw.Primaries {
		if entry.PG == nil || *entry.PG == "" || entry.OSD == nil || *entry.OSD < 0 || *entry.OSD >= noOSD {
			return mergeMap{}, fmt.Errorf("osd dump: a primary override lacks its PG or its OSD")
		}
		if _, twice := got.Primaries[*entry.PG]; twice {
			return mergeMap{}, fmt.Errorf("osd dump: two primary overrides of PG %s", *entry.PG)
		}
		got.Primaries[*entry.PG] = *entry.OSD
	}
	return got, nil
}

// noOSD is the placeholder Ceph reports in place of an OSD where a PG has
// none (CRUSH_ITEM_NONE).
const noOSD = 0x7fffffff

// pgReport is the state, the acting primary and the acting set that the
// manager reports for one PG. The primary is -1 for a PG without one, and
// the acting set may be empty or hold noOSD while the PG is placed anew.
type pgReport struct {
	State   string
	Primary int
	Acting  []int
}

// activeClean reports whether the PG state names both active and clean,
// which is what the manager requires of a PG before it merges it.
func (r pgReport) activeClean() bool {
	flags := strings.Split(r.State, "+")
	return slices.Contains(flags, "active") && slices.Contains(flags, "clean")
}

// served reports whether the PG is active and clean with a primary that is
// a member of an acting set of OSDs only.
func (r pgReport) served() bool {
	return r.activeClean() && r.Primary >= 0 && r.Primary < noOSD && slices.Contains(r.Acting, r.Primary) &&
		!slices.ContainsFunc(r.Acting, func(osd int) bool { return osd < 0 || osd >= noOSD })
}

// mergePrimaries returns the acting primaries the reports of a pool name for
// its merge source and its parent. Both PGs must be in the reports and
// served: a PG that is missing, not active and clean, or without a primary
// in its acting set has no primary to compare.
func mergePrimaries(pgs map[string]pgReport, source, parent string) (sourcePrimary, parentPrimary int, err error) {
	primaries := [2]int{}
	for i, pg := range []string{source, parent} {
		report, reported := pgs[pg]
		if !reported {
			return 0, 0, fmt.Errorf("PG %s is not among the reported PGs: %+v", pg, pgs)
		}
		if !report.served() {
			return 0, 0, fmt.Errorf("PG %s is not active and clean with a primary in its acting set: %+v", pg, report)
		}
		primaries[i] = report.Primary
	}
	return primaries[0], primaries[1], nil
}

func readMap(lab *harness.Lab) mergeMap {
	lab.T.Helper()
	dump, err := lab.Cluster.Ceph(lab.Ctx, "osd", "dump", "--format", "json")
	if err != nil {
		lab.T.Fatal(err)
	}
	got, err := parseMergeMap(dump)
	if err != nil {
		lab.T.Fatal(err)
	}
	return got
}

// readCheckedMap is readMap with the requirement that the control pool is as it was.
func readCheckedMap(lab *harness.Lab, plan mergePlan) mergeMap {
	lab.T.Helper()
	current := readMap(lab)
	if err := plan.checkControl(current); err != nil {
		lab.T.Fatal(err)
	}
	return current
}

// readReports returns the PGs that the manager reports for the pool, and whether it says that
// it has their reports.
func readReports(lab *harness.Lab, pool *mergePool) (map[string]pgReport, bool) {
	lab.T.Helper()
	snapshot, err := pool.PGs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	got := map[string]pgReport{}
	for _, pg := range snapshot.PGs {
		got[string(pg.PGID)] = pgReport{State: pg.State, Primary: pg.ActingPrimary, Acting: pg.Acting}
	}
	return got, snapshot.PGReady
}
