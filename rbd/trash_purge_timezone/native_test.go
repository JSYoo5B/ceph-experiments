package trash_purge_timezone_test

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// trashPurgeProgram moves images to a pool's trash or purges it with the
// Python binding.
//
//go:embed trash_purge.py
var trashPurgeProgram string

// trashPurgeZones are the clients. Each purges a pool of its own, the client
// in UTC first.
var trashPurgeZones = []trashPurgeZone{
	{"utc", "UTC0", 0},
	{"ahead-9h", "TST-9", 9 * 3600},
	{"behind-9h", "TST9", -9 * 3600},
}

// trashPurgeDelays are the deferment delays of the images of one pool, by
// image name. The cutoff of the purge lies trashPurgeCutoff after the last
// image was moved to the trash, between the second and the third deadline.
// A cutoff read trashPurgeShift early falls between the first and the
// second, and one read that much late between the third and the fourth.
var trashPurgeDelays = map[string]time.Duration{
	"due-10m": 10 * time.Minute,
	"due-6h":  6 * time.Hour,
	"due-15h": 15 * time.Hour,
	"due-30h": 30 * time.Hour,
}

const (
	trashPurgeCutoff = 10 * time.Hour
	trashPurgeShift  = 9 * time.Hour
	// trashPurgeMargin is how far every deadline of every pool must lie
	// from the cutoff and from the cutoff shifted either way.
	trashPurgeMargin = 30 * time.Minute
)

// TestRBDTrashPurgeCutoffAcrossClientTimezones reports whether RBD.trash_purge
// of the Python binding reads a UTC-aware cutoff as local time and so purges
// other images in another client timezone.
func TestRBDTrashPurgeCutoffAcrossClientTimezones(t *testing.T) {
	// Given three pools with images in the trash that are due after 10 minutes,
	// 6, 15 and 30 hours, and a cutoff after 10 hours. Read nine hours early or
	// late, it keeps other images.
	lab := harness.Start(t)
	moved, last := moveToTrash(t, lab)
	cutoff := last + int64(trashPurgeCutoff/time.Second)
	if err := trashPurgeBracket(moved, cutoff); err != nil {
		t.Fatalf("condition not established: %v", err)
	}

	// When clients in UTC, UTC+9 and UTC-9 purge a pool each with that cutoff
	// as a datetime in UTC.
	purges := purgeTrash(t, lab, moved, cutoff)

	// Then an affected binding keeps the images of the shifted cutoff outside
	// UTC, and a fixed one those that are due after the cutoff everywhere.
	lab.Report(judgeTrashPurges(cutoff, purges))
}

// moveToTrash puts the images of every pool into its trash before any purge,
// from a process in UTC, so that one cutoff can be chosen for all of them. It
// returns the entries by pool and when the last image was moved.
func moveToTrash(t *testing.T, lab *harness.Lab) (map[string][]trashPurgeEntry, int64) {
	t.Helper()
	delays := map[string]int64{}
	for name, delay := range trashPurgeDelays {
		delays[name] = int64(delay / time.Second)
	}
	encoded, err := json.Marshal(delays)
	if err != nil {
		t.Fatal(err)
	}
	moved := map[string][]trashPurgeEntry{}
	var last int64
	for _, zone := range trashPurgeZones {
		pool := zone.pool()
		got, out := runTrashPurge(t, lab, "UTC0", "move", pool, string(encoded))
		if len(got.Before) != len(delays) {
			t.Fatalf("condition not established: the trash of %s holds %d images, want %d: %s", pool, len(got.Before), len(delays), out)
		}
		names, ids := map[string]bool{}, map[string]bool{}
		for _, entry := range got.Before {
			if names[entry.Name] || ids[entry.ID] {
				t.Fatalf("duplicate entry in %s: %v", pool, entry)
			}
			names[entry.Name], ids[entry.ID] = true, true
			delay, ok := delays[entry.Name]
			if !ok || entry.ID == "" || entry.Deadline < got.Started+delay-120 || entry.Deadline > got.Moved+delay+120 {
				t.Fatalf("condition not established: %s in the trash of %s has the deadline %d, want its delay after the moves (%d to %d) within two minutes: %s", entry.Name, pool, entry.Deadline, got.Started, got.Moved, out)
			}
		}
		moved[pool], last = got.Before, max(last, got.Moved)
	}
	return moved, last
}

// purgeTrash purges the pool of each zone from a client in that timezone.
func purgeTrash(t *testing.T, lab *harness.Lab, moved map[string][]trashPurgeEntry, cutoff int64) []trashPurge {
	t.Helper()
	t.Logf("cutoff of every purge: %d (%s)", cutoff, time.Unix(cutoff, 0).UTC().Format(time.RFC3339))
	var purges []trashPurge
	for _, zone := range trashPurgeZones {
		got, out := runTrashPurge(t, lab, zone.tz, "purge", zone.pool(), fmt.Sprint(cutoff))
		t.Logf("%s: %s", zone.name, out)
		purges = append(purges, trashPurge{Zone: zone, Moved: moved[zone.pool()], Got: got})
	}
	return purges
}

// runTrashPurge runs the program in a process with the timezone tz and also
// returns what it printed.
func runTrashPurge(t *testing.T, lab *harness.Lab, tz string, args ...string) (trashPurgeOutcome, string) {
	t.Helper()
	out := lab.Exec(append([]string{"env", "TZ=" + tz, "python3", "-c", trashPurgeProgram}, args...)...)
	return harness.Decode[trashPurgeOutcome](t, out), out
}
