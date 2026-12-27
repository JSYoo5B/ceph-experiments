package rbd_trash_purge_timezone_test

import "testing"

// These cases feed synthetic trash listings to judgeTrashPurge. They are not
// native evidence of what a purge removes.
func TestJudgeTrashPurgeAttributesOnlyTheShiftedSetToTheTimezone(t *testing.T) {
	const hour, cutoff = int64(3600), int64(1_800_000_000)
	// Deadlines 10 minutes, 6 hours, 15 hours and 30 hours after moves that
	// ended 10 hours before the cutoff.
	before := []trashPurgeEntry{
		{ID: "a1", Name: "due-10m", Deadline: cutoff - 10*hour + 600},
		{ID: "a2", Name: "due-15h", Deadline: cutoff + 5*hour},
		{ID: "a3", Name: "due-30h", Deadline: cutoff + 20*hour},
		{ID: "a4", Name: "due-6h", Deadline: cutoff - 4*hour},
	}
	byInstant := []trashPurgeEntry{before[1], before[2]}
	early := []trashPurgeEntry{before[1], before[2], before[3]}
	late := []trashPurgeEntry{before[2]}
	other := []trashPurgeEntry{{ID: "b2", Name: "due-15h", Deadline: before[1].Deadline}, before[2]}
	for _, tc := range []struct {
		name             string
		offset, shift    int64
		after            []trashPurgeEntry
		shifted, invalid bool
	}{
		{name: "utc keeps the set of the instant", after: byInstant},
		{name: "ahead keeps the set of the instant", offset: 9 * hour, shift: -9 * hour, after: byInstant},
		{name: "behind keeps the set of the instant", offset: -9 * hour, shift: 9 * hour, after: byInstant},
		{name: "ahead keeps the set of the early reading", offset: 9 * hour, shift: -9 * hour, after: early, shifted: true},
		{name: "behind keeps the set of the late reading", offset: -9 * hour, shift: 9 * hour, after: late, shifted: true},
		{name: "utc removes nothing", after: before, invalid: true},
		{name: "utc removes everything", invalid: true},
		{name: "utc keeps the set of a shifted reading", after: early, invalid: true},
		{name: "ahead removes everything", offset: 9 * hour, shift: -9 * hour, invalid: true},
		{name: "ahead removes nothing", offset: 9 * hour, shift: -9 * hour, after: before, invalid: true},
		{name: "ahead keeps the set of the late reading", offset: 9 * hour, shift: -9 * hour, after: late, invalid: true},
		{name: "behind keeps the set of the early reading", offset: -9 * hour, shift: 9 * hour, after: early, invalid: true},
		{name: "behind keeps an image of another id", offset: -9 * hour, shift: 9 * hour, after: other, invalid: true},
		{name: "ahead misses the set without a shifted reading", offset: 9 * hour, after: early, invalid: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shifted, err := judgeTrashPurge(tc.offset, cutoff, cutoff+tc.shift, before, tc.after)
			if shifted != tc.shifted || (err != nil) != tc.invalid {
				t.Fatalf("shifted=%v err=%v", shifted, err)
			}
		})
	}
}

func TestDeadlineSeparation(t *testing.T) {
	const cutoff = 100000
	entries := []trashPurgeEntry{{Deadline: cutoff - 35000}, {Deadline: cutoff - 14400}, {Deadline: cutoff + 18000}, {Deadline: cutoff + 72000}}
	pools := map[string][]trashPurgeEntry{"test": entries}
	if err := trashPurgeBracket(pools, cutoff); err != nil {
		t.Fatal(err)
	}
	for _, deadline := range []int64{cutoff - 32400, cutoff - 1, cutoff + 32400, cutoff + 10000} {
		entries[1].Deadline = deadline
		if err := trashPurgeBracket(pools, cutoff); err == nil {
			t.Errorf("accepted deadline %d", deadline)
		}
	}
}
