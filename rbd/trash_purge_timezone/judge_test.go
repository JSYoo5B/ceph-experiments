package trash_purge_timezone_test

import (
	"fmt"
	"maps"
	"slices"
	"time"
)

// trashPurgeZone is a client timezone. A POSIX timezone string needs no zone
// database: "TST-9" is nine hours ahead of UTC and "TST9" nine behind.
type trashPurgeZone struct {
	name, tz string
	// offset is the distance from UTC in seconds.
	offset int64
}

func (z trashPurgeZone) pool() string { return "tc-trash-purge-" + z.name }

// trashPurgeEntry is one image in a pool's trash, with its deadline in
// seconds since the epoch.
type trashPurgeEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Deadline int64  `json:"deadline"`
}

// trashPurgeOutcome is what trash_purge.py reports, with times in seconds
// since the epoch. Started and Moved bound the moves to the trash. MkTime is
// the local-time reading of the cutoff's fields.
type trashPurgeOutcome struct {
	UTCOffset int64             `json:"utc_offset"`
	Started   int64             `json:"started"`
	Moved     int64             `json:"moved"`
	Cutoff    int64             `json:"cutoff"`
	MkTime    int64             `json:"mktime"`
	Before    []trashPurgeEntry `json:"before"`
	After     []trashPurgeEntry `json:"after"`
}

// trashPurge is one purge: the client's timezone, the trash when the images
// had been moved there and what the purge reported.
type trashPurge struct {
	Zone  trashPurgeZone
	Moved []trashPurgeEntry
	Got   trashPurgeOutcome
}

// trashPurgeBracket checks that, in every pool, no deadline lies within
// trashPurgeMargin of the cutoff or of the cutoff shifted by trashPurgeShift
// either way, and that the cutoff has the two shortest delays before it, the
// early reading one and the late reading three.
func trashPurgeBracket(pools map[string][]trashPurgeEntry, cutoff int64) error {
	shift, margin := int64(trashPurgeShift/time.Second), int64(trashPurgeMargin/time.Second)
	for _, pool := range slices.Sorted(maps.Keys(pools)) {
		for at, due := range map[int64]int{cutoff - shift: 1, cutoff: 2, cutoff + shift: 3} {
			ended := 0
			for _, entry := range pools[pool] {
				if entry.Deadline > at-margin && entry.Deadline < at+margin {
					return fmt.Errorf("%s in the trash of %s has the deadline %d, within %s of %d (the cutoff %d shifted by %s)", entry.Name, pool, entry.Deadline, trashPurgeMargin, at, cutoff, time.Duration(at-cutoff)*time.Second)
				}
				if entry.Deadline <= at {
					ended++
				}
			}
			if ended != due {
				return fmt.Errorf("%d deadlines in the trash of %s end by %d (the cutoff %d shifted by %s), want %d: %v", ended, pool, at, cutoff, time.Duration(at-cutoff)*time.Second, due, pools[pool])
			}
		}
	}
	return nil
}

// judgeTrashPurges returns a symptom for each client that kept the images that
// its local reading of the cutoff keeps. The first purge is the control from
// UTC, where both readings agree.
func judgeTrashPurges(cutoff int64, purges []trashPurge) ([]string, error) {
	if len(purges) != 3 || purges[0].Zone.offset != 0 {
		return nil, fmt.Errorf("need the purge from UTC and two others, got %d", len(purges))
	}
	var symptoms []string
	for _, purge := range purges {
		symptom, err := judgeTrashPurge(cutoff, purge)
		if err != nil {
			return nil, err
		}
		symptoms = append(symptoms, symptom...)
	}
	return symptoms, nil
}

// judgeTrashPurge compares the complete entries, including IDs and deadlines.
// The Python listing is sorted by image name before and after every purge.
func judgeTrashPurge(cutoff int64, purge trashPurge) ([]string, error) {
	offset, got := purge.Zone.offset, purge.Got
	if got.UTCOffset != offset || got.Cutoff != cutoff || got.MkTime != cutoff-offset || !slices.Equal(got.Before, purge.Moved) {
		return nil, fmt.Errorf("%s: wrong timezone, cutoff or initial trash", purge.Zone.name)
	}
	if len(got.Before) != 4 {
		return nil, fmt.Errorf("%s: invalid initial trash", purge.Zone.name)
	}
	kept := func(at int64) []trashPurgeEntry {
		var entries []trashPurgeEntry
		for _, entry := range got.Before {
			if entry.Deadline > at {
				entries = append(entries, entry)
			}
		}
		return entries
	}
	instant, local := kept(cutoff), kept(got.MkTime)
	if len(instant) != 2 || offset != 0 && slices.Equal(instant, local) {
		return nil, fmt.Errorf("%s: deadlines do not distinguish cutoff readings", purge.Zone.name)
	}
	if slices.Equal(got.After, instant) {
		return nil, nil
	}
	if offset != 0 && slices.Equal(got.After, local) {
		return []string{fmt.Sprintf("%s retained the set for a %+d h shift", purge.Zone.name, -offset/3600)}, nil
	}
	return nil, fmt.Errorf("UTC offset %d: retained %v, expected %v by instant or %v by local reading", offset, got.After, instant, local)
}
