package optimized_ec_deferred_create_short_pg_temp

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type createCase struct {
	// optimizations gives new erasure coded pools the flag allow_ec_optimizations.
	optimizations bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestDeferredCreate creates an EC pool while an OSD has too many placement groups, and then
// makes room for them.
func TestDeferredCreate(t *testing.T) {
	for name, c := range map[string]createCase{
		"without optimizations": {
			optimizations:        false,
			reproducesOnAffected: false,
		},
		"with optimizations": {
			optimizations:        true,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testDeferredCreate(t, c) })
	}
}

func testDeferredCreate(t *testing.T, c createCase) {
	// Given a pool with 64 placement groups. osd.0 has more of them than its new limit of 24,
	// but the 16 of another pool alone would stay below it.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mon", "mon_allow_pool_delete", "true")
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "tc-k2m1", "k=2", "m=1", "crush-failure-domain=osd")
	if c.optimizations {
		lab.Exec("ceph", "config", "set", "mon", "osd_pool_default_flag_ec_optimizations", "true")
	}
	limitGroups(lab, 250)
	lab.Exec("ceph", "osd", "pool", "create", "tc-filler", "64", "64", "replicated", "--size", "3", "--autoscale-mode", "off")
	waitActive(lab, "tc-filler", 64)
	limitGroups(lab, 24)

	// When an EC pool is created, and osd.0 withholds the creation of its groups until the
	// other pool is deleted.
	lab.Exec("ceph", "osd", "pool", "create", "tc-ec", "16", "16", "erasure", "tc-k2m1", "--autoscale-mode", "off")
	requireOptimizations(lab, "tc-ec", c.optimizations)
	waitWithheld(lab, "tc-ec")
	lab.Exec("ceph", "osd", "pool", "delete", "tc-filler", "tc-filler", "--yes-i-really-really-mean-it")

	// Then all groups become active. The defect is reproduced if daemons abort instead,
	// because osd.0 asks for a temporary acting set that is shorter than the pool is wide.
	active, daemons := waitActiveOrEnd(lab, "tc-ec", 16)
	if !c.reproducesOnAffected {
		requireActive(t, active, 16, daemons)
		return
	}
	switch {
	case abortedInMapping(daemons):
		lab.Reproduced("daemons abort when an OSD resumes the creation of groups in an optimized EC pool")
	case allRun(daemons) && active == 16:
		lab.NotReproduced()
	default:
		t.Fatalf("%d of 16 groups are active, and the daemons are: %+v", active, daemons)
	}
}
