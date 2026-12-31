package snap_schedule_ignores_mds_snap_limit

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/cephfs/snapschedule"
)

type limitCase struct {
	// section is where the limit of 200 snapshots for each directory is set. The manager
	// itself reads managerLimit then.
	section, managerLimit string
	// retention is how many snapshots the schedule keeps.
	retention int
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestRetentionWithRaisedLimit gives a directory with 130 scheduled snapshots a schedule
// with a retention.
func TestRetentionWithRaisedLimit(t *testing.T) {
	for name, c := range map[string]limitCase{
		"limit for all daemons, retention of 10": {
			section: "global", managerLimit: "200", retention: 10,
			reproducesOnAffected: false,
		},
		"limit for all daemons, retention of 150": {
			section: "global", managerLimit: "200", retention: 150,
			reproducesOnAffected: false,
		},
		"limit for the MDS, retention of 150": {
			section: "mds", managerLimit: "100", retention: 150,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRetention(t, c) })
	}
}

func testRetention(t *testing.T, c limitCase) {
	// Given an MDS that allows 200 snapshots of a directory instead of 100, and a directory
	// with 130 old scheduled snapshots.
	lab := harness.Start(t)
	enableSchedules(lab)
	lab.Exec("ceph", "config", "set", c.section, "mds_max_snaps_per_dir", "200")
	waitLimit(lab, activeMDS(lab), "200")
	waitLimit(lab, activeManager(lab), c.managerLimit)
	createScheduledSnapshots(lab, "/directory", old)

	// When a schedule for every minute with the retention has taken two snapshots. It takes
	// the second one after the first pass of the retention.
	got := runSchedule(lab, snapschedule.Config{
		Path: "/directory", Repeat: "1m", Retention: map[string]int{"n": c.retention},
	}, 2)
	requireNew(t, got, 2)

	// Then the directory has as many snapshots as the retention keeps. The defect is
	// reproduced if it has one less than the default limit of 100, which the manager takes
	// for the limit of the MDS.
	if !c.reproducesOnAffected {
		requireKept(t, got, c.retention)
		return
	}
	switch {
	case got.keptBy(100 - 1):
		lab.Reproduced("the retention deletes snapshots that the limit of the MDS allows")
	case got.keptBy(c.retention):
		lab.NotReproduced()
	default:
		t.Fatalf("the snapshots match neither the retention nor the default limit: %+v", got)
	}
}
