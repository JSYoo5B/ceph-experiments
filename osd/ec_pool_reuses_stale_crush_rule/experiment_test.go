package ec_pool_reuses_stale_crush_rule

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestStaleCRUSHRule creates an erasure coded pool with the name of a deleted pool and
// another profile.
func TestStaleCRUSHRule(t *testing.T) {
	// Given three OSDs on one host, and profiles that spread the three shards over hosts or
	// over OSDs. A pool that needs three OSDs works, and one that needs three hosts does not.
	lab := harness.Start(t)
	for _, osd := range []string{"osd.0", "osd.1", "osd.2"} {
		// Each OSD is a CRUSH host of its own after its start.
		lab.Exec("ceph", "osd", "crush", "set", osd, "1.0", "root=default", "host=tc-host")
	}
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "by-host", "k=2", "m=1", "crush-failure-domain=host")
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "by-osd", "k=2", "m=1", "crush-failure-domain=osd")
	createPool(lab, "control", "by-osd")
	requireWorks(t, readPool(lab, "control"))
	createPool(lab, "again", "by-host")
	requireNeedsHosts(t, readPool(lab, "again"))

	// When the pool that needs three hosts is deleted, and a new one with its name has the
	// profile for OSDs.
	lab.Exec("ceph", "config", "set", "mon", "mon_allow_pool_delete", "true")
	lab.Exec("ceph", "osd", "pool", "delete", "again", "again", "--yes-i-really-really-mean-it")
	createPool(lab, "again", "by-osd")

	// Then the new pool has a rule for OSDs and works. The defect is reproduced if it has the
	// rule for hosts of the deleted pool, so that it cannot serve a write.
	switch got := readPool(lab, "again"); got {
	case poolState{Domain: "host", Active: false, Written: false}:
		lab.Reproduced("the new pool has the CRUSH rule of the deleted one, its placement groups are not active and a write got no answer")
	case poolState{Domain: "osd", Active: true, Written: true}:
		lab.NotReproduced()
	default:
		t.Fatalf("the pool neither has the old rule nor works: %+v", got)
	}
}
