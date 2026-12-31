package copy_from_leaves_stale_omap_on_recovered_replica

import (
	"slices"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

func stopOSDs(lab *harness.Lab, ids ...int) {
	lab.T.Helper()
	timeout := 20 * time.Second
	for _, osd := range findOSDs(lab, ids) {
		if err := osd.Stop(lab.Ctx, &timeout); err != nil {
			lab.T.Fatal(err)
		}
	}
}

func startOSDs(lab *harness.Lab, ids ...int) {
	lab.T.Helper()
	for _, osd := range findOSDs(lab, ids) {
		if err := osd.Start(lab.Ctx); err != nil {
			lab.T.Fatal(err)
		}
	}
}

func findOSDs(lab *harness.Lab, ids []int) []*ceph.OSDContainer {
	lab.T.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		lab.T.Fatal(err)
	}
	var found []*ceph.OSDContainer
	for _, osd := range osds {
		if slices.Contains(ids, osd.ID) {
			found = append(found, osd)
		}
	}
	if len(found) != len(ids) {
		lab.T.Fatalf("found %d of the OSDs %v", len(found), ids)
	}
	return found
}

// group is the part of "ceph pg ls-by-pool" that the test reads.
type group struct {
	ID        string `json:"pgid"`
	State     string `json:"state"`
	Acting    []int  `json:"acting"`
	DeepScrub string `json:"last_deep_scrub_stamp"`
}

// readGroup reads the only placement group of the pool.
func readGroup(lab *harness.Lab) group {
	lab.T.Helper()
	groups := harness.Decode[struct {
		Groups []group `json:"pg_stats"`
	}](lab.T, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Groups
	if len(groups) != 1 {
		lab.T.Fatalf("the pool has %d placement groups", len(groups))
	}
	return groups[0]
}

// waitActiveOn waits until the placement group is active on this number of OSDs, and clean if
// that is all three. It returns the OSDs, of which the first one is the primary.
func waitActiveOn(lab *harness.Lab, osds int) []int {
	lab.T.Helper()
	for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(time.Second) {
		g := readGroup(lab)
		if len(g.Acting) == osds && strings.HasPrefix(g.State, "active") && (osds < 3 || strings.HasPrefix(g.State, "active+clean")) {
			lab.T.Logf("%+v", g)
			return g.Acting
		}
		if time.Now().After(deadline) {
			lab.T.Fatalf("condition not established: the placement group on %d OSDs: %+v", osds, g)
		}
	}
}
