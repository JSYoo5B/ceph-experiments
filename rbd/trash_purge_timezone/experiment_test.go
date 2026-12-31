package trash_purge_timezone

import (
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

type timezoneCase struct {
	pool string
	// timezone is a POSIX string, in which TST-9 is nine hours ahead of UTC.
	timezone  string
	utcOffset time.Duration
	// reproducesOnAffected tells whether an affected version shows the defect. No version
	// shows it in the other case, which is the control.
	reproducesOnAffected bool
}

// TestTrashPurge purges the trash of a pool with the Python binding up to a time in UTC, from
// clients in different timezones.
func TestTrashPurge(t *testing.T) {
	// The cases share the cluster: each has a pool of its own.
	lab := harness.Start(t)
	for name, c := range map[string]timezoneCase{
		"UTC": {
			pool:                 "tc-trash-purge-utc",
			timezone:             "UTC0",
			utcOffset:            0,
			reproducesOnAffected: false,
		},
		"nine hours ahead of UTC": {
			pool:                 "tc-trash-purge-ahead-9h",
			timezone:             "TST-9",
			utcOffset:            9 * time.Hour,
			reproducesOnAffected: true,
		},
		"nine hours behind UTC": {
			pool:                 "tc-trash-purge-behind-9h",
			timezone:             "TST9",
			utcOffset:            -9 * time.Hour,
			reproducesOnAffected: true,
		},
	} {
		t.Run(name, func(t *testing.T) { testTrashPurge(lab.In(t), c) })
	}
}

func testTrashPurge(lab *harness.Lab, c timezoneCase) {
	// Given four images in the trash that are protected for different times, and a cutoff after
	// ten hours, by which two of them are due. Nine hours earlier it is one, and later three.
	trash := moveToTrash(lab, c.pool, 10*time.Minute, 6*time.Hour, 15*time.Hour, 30*time.Hour)
	cutoff := now(lab).Add(10 * time.Hour)
	requireEndedBy(lab.T, trash, cutoff.Add(-9*time.Hour), 1)
	requireEndedBy(lab.T, trash, cutoff, 2)
	requireEndedBy(lab.T, trash, cutoff.Add(9*time.Hour), 3)

	// When a client in the timezone purges the trash with the cutoff as a datetime in UTC.
	asLocalTime := purgeTrash(lab, c.pool, c.timezone, cutoff)
	requireOffset(lab.T, cutoff, asLocalTime, c.utcOffset)
	kept := listTrash(lab, c.pool)

	// Then the images whose protection ends after the cutoff are still in the trash. The defect
	// is reproduced if they are those for the cutoff read as local time.
	want := protectedAfter(trash, cutoff)
	if !c.reproducesOnAffected {
		requireTrash(lab.T, kept, want)
		return
	}
	switch {
	case slices.Equal(kept, protectedAfter(trash, asLocalTime)):
		lab.Reproduced("the purge read the cutoff in UTC as local time and kept other images")
	case slices.Equal(kept, want):
		lab.NotReproduced()
	default:
		lab.T.Fatalf("the trash has %v, want %v", kept, want)
	}
}
