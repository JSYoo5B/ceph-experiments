package mclock_limit_stays_after_profile_change

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	pool = "tc-pool"

	profileOption     = "osd_mclock_profile"
	limitOption       = "osd_mclock_scheduler_background_recovery_lim"
	reservationOption = "osd_mclock_scheduler_background_recovery_res"
	// customShare is a share of the bandwidth of an OSD. With this one the recovery of an
	// object takes many minutes. No built-in profile has it.
	customShare = "0.00001"
)

// writeObjects writes objects of 4 MiB.
func writeObjects(lab *harness.Lab, count int) {
	lab.T.Helper()
	lab.Exec("sh", "-ec", `
head -c 4194304 /dev/urandom > /tmp/content
for number in $(seq "$1"); do rados --pool "$0" put "object-$number" /tmp/content; done
rm /tmp/content`, pool, strconv.Itoa(count))
}

// settings has the profile, and the limit and the reservation of the recovery, that an OSD
// reports.
type settings struct {
	Profile, Limit, Reservation string
}

func readSettings(lab *harness.Lab, osd int) settings {
	lab.T.Helper()
	get := func(option string) string {
		lab.T.Helper()
		return harness.Decode[map[string]string](lab.T, lab.Exec("ceph", "tell", "osd."+strconv.Itoa(osd), "config", "get", option))[option]
	}
	return settings{Profile: get(profileOption), Limit: get(limitOption), Reservation: get(reservationOption)}
}

func readAllSettings(lab *harness.Lab) [3]settings {
	lab.T.Helper()
	var all [3]settings
	for osd := range all {
		all[osd] = readSettings(lab, osd)
	}
	return all
}

// waitSettings waits until all OSDs report what the function accepts.
func waitSettings(lab *harness.Lab, accepted func([3]settings) bool) {
	lab.T.Helper()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) ([3]settings, bool, error) {
		got := readAllSettings(lab)
		return got, accepted(got), nil
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the OSDs report %+v: %v", last.Value, err)
	}
	lab.T.Logf("the OSDs report %+v", last.Value)
}

// useCustomLimit changes all OSDs to the profile "custom" with the low limit. The reservation
// gets the same value, because an OSD serves reserved work without regard to the limit.
func useCustomLimit(lab *harness.Lab) {
	lab.T.Helper()
	lab.Exec("ceph", "config", "set", "osd", profileOption, "custom")
	lab.Exec("ceph", "config", "set", "osd", limitOption, customShare)
	lab.Exec("ceph", "config", "set", "osd", reservationOption, customShare)
	waitSettings(lab, func(all [3]settings) bool {
		for _, osd := range all {
			if osd.Profile != "custom" || !equalNumbers(osd.Limit, customShare) || !equalNumbers(osd.Reservation, customShare) {
				return false
			}
		}
		return true
	})
}

// equalNumbers compares values that can have different numbers of digits.
func equalNumbers(a, b string) bool {
	x, errX := strconv.ParseFloat(a, 64)
	y, errY := strconv.ParseFloat(b, 64)
	return errX == nil && errY == nil && x == y
}

// removeOptions removes the options in this order. It waits for the OSDs in between, so each
// removal reaches them as a change of its own.
func removeOptions(lab *harness.Lab, original [3]settings, options ...string) {
	lab.T.Helper()
	for i, option := range options {
		before := readAllSettings(lab)
		lab.Exec("ceph", "config", "rm", "osd", option)
		waitSettings(lab, func(all [3]settings) bool {
			if i == len(options)-1 {
				return all == original
			}
			for osd := range all {
				if all[osd] == before[osd] {
					return false
				}
			}
			return true
		})
	}
}

// recoverThirdCopy raises the number of copies to three and returns how many copies are
// still missing after a minute, or 0 as soon as none is.
func recoverThirdCopy(lab *harness.Lab) int {
	lab.T.Helper()
	lab.Exec("ceph", "osd", "pool", "set", pool, "size", "3")
	changed := harness.Decode[struct {
		Epoch int `json:"epoch"`
	}](lab.T, lab.Exec("ceph", "osd", "dump", "--format", "json")).Epoch
	start := time.Now()
	last, err := harness.Poll(lab.Ctx, time.Minute, 30*time.Second, time.Second, func(context.Context) (placementGroup, bool, error) {
		pg := readPlacementGroup(lab)
		return pg, pg.recovered(changed), nil
	})
	lab.T.Logf("after %s: %+v, %v", time.Since(start).Round(time.Second), last.Value, err)
	if err == nil {
		return 0
	}
	if last.Value.Epoch < changed || len(last.Value.Up) != 3 || last.Value.Stats.Degraded == 0 {
		lab.T.Fatalf("condition not established: no recovery of a third copy: %+v", last.Value)
	}
	return last.Value.Stats.Degraded
}

// placementGroup is the only one of the pool.
type placementGroup struct {
	State string `json:"state"`
	// Up has the OSDs that shall have a copy. Acting lacks those without a complete one.
	Up     []int `json:"up"`
	Acting []int `json:"acting"`
	// Epoch is that of the OSD map with which the OSD reported these values.
	Epoch int `json:"reported_epoch"`
	Stats struct {
		Degraded int `json:"num_objects_degraded"`
	} `json:"stat_sum"`
}

// recovered tells whether all three copies are complete in a report from after the change.
func (pg placementGroup) recovered(changed int) bool {
	return pg.Epoch >= changed && len(pg.Acting) == 3 && strings.HasPrefix(pg.State, "active+clean")
}

func readPlacementGroup(lab *harness.Lab) placementGroup {
	lab.T.Helper()
	pgs := harness.Decode[struct {
		Stats []placementGroup `json:"pg_stats"`
	}](lab.T, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Stats
	if len(pgs) != 1 {
		lab.T.Fatalf("the pool has the placement groups %+v, want one", pgs)
	}
	return pgs[0]
}
