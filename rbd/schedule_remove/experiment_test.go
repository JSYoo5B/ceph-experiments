package schedule_remove

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const einval = 22

type scheduleCase struct {
	command     string
	hasSchedule bool
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other cases, which are the controls.
	reproducesOnAffected bool
}

// TestRemoveMalformedSchedule removes RBD schedules with an interval or a start time that is
// not valid.
func TestRemoveMalformedSchedule(t *testing.T) {
	// The cases share the cluster: they run one after another, and each removes the schedule
	// that it adds.
	lab := harness.Start(t)
	lab.Exec("ceph", "mgr", "module", "enable", "rbd_support")
	for name, c := range map[string]scheduleCase{
		"trash purge with a schedule": {
			command:              "trash purge",
			hasSchedule:          true,
			reproducesOnAffected: false,
		},
		"trash purge without a schedule": {
			command:              "trash purge",
			hasSchedule:          false,
			reproducesOnAffected: true,
		},
		"mirror snapshot with a schedule": {
			command:              "mirror snapshot",
			hasSchedule:          true,
			reproducesOnAffected: false,
		},
		"mirror snapshot without a schedule": {
			command:              "mirror snapshot",
			hasSchedule:          false,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testRemoveMalformedSchedule(lab.In(t), c) })
	}
}

func testRemoveMalformedSchedule(lab *harness.Lab, c scheduleCase) {
	// Given a cluster without a schedule, or with one of two days for all pools.
	requireSchedules(lab, c.command, 0)
	if c.hasSchedule {
		addSchedule(lab, c.command, "2d")
		requireSchedules(lab, c.command, 1)
	}
	before := listSchedules(lab, c.command)

	// When a client removes a schedule with an invalid interval, and one with an invalid start
	// time.
	interval := removeSchedule(lab, c.command, "dummy")
	requireSameSchedules(lab, c.command, before)
	startTime := removeSchedule(lab, c.command, "1d", "dummy")
	requireSameSchedules(lab, c.command, before)

	// Then both commands fail with EINVAL. The defect is reproduced if both succeed.
	if !c.reproducesOnAffected {
		requireRefused(lab.T, interval, startTime)
		return
	}
	switch {
	case interval == 0 && startTime == 0:
		lab.Reproduced("the removal of a schedule with invalid arguments succeeds without a schedule")
	case interval == einval && startTime == einval:
		lab.NotReproduced()
	default:
		lab.T.Fatalf("exit code %d for an invalid interval, and %d for an invalid start time", interval, startTime)
	}
}
