package rbd_trash_purge_timezone_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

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

// trashPurgeScript has two modes. "move" creates the images of a pool, moves
// them to its trash and reports the trash. "purge" purges the trash of a
// pool with a timezone-aware datetime of the instant it is given, in seconds
// since the epoch, and reports the trash before and after. It runs in the
// client process timezone its environment gives it.
const trashPurgeScript = `import calendar,datetime,json,sys,time
import rados,rbd
mode,pool=sys.argv[1],sys.argv[2]
def epoch(d):
    return int(d.timestamp()) if d.tzinfo else calendar.timegm(d.timetuple())
def trash(r,ioctx):
    return sorted(({'id':e['id'],'name':e['name'],'deadline':epoch(e['deferment_end_time'])} for e in r.trash_list(ioctx)),key=lambda e:e['name'])
with rados.Rados(conffile='/etc/ceph/ceph.conf',conf={'keyring':'/etc/ceph/ceph.client.admin.keyring','rados_osd_op_timeout':'30','rados_mon_op_timeout':'30'}) as cluster:
    with cluster.open_ioctx(pool) as ioctx:
        r=rbd.RBD()
        out={'utc_offset':-time.timezone}
        if mode=='move':
            out['started']=int(time.time())
            for name,delay in json.loads(sys.argv[3]).items():
                r.create(ioctx,name,1<<20)
                r.trash_move(ioctx,name,delay)
            out['moved']=int(time.time())
            out['before']=trash(r,ioctx)
        else:
            cutoff=datetime.datetime.fromtimestamp(int(sys.argv[3]),datetime.timezone.utc)
            out.update({'cutoff':int(cutoff.timestamp()),'mktime':int(time.mktime(cutoff.timetuple()))})
            out['before']=trash(r,ioctx)
            r.trash_purge(ioctx,cutoff)
            out['after']=trash(r,ioctx)
        print(json.dumps(out))
`

// trashPurgeOutcome is what trashPurgeScript reports, with times in seconds
// since the epoch. Started and Moved bound the moves to the trash. MkTime is
// the local-time reading of the cutoff's fields.
type trashPurgeOutcome struct {
	UTCOffset int64 `json:"utc_offset"`
	Started   int64 `json:"started"`
	Moved     int64 `json:"moved"`
	Cutoff    int64 `json:"cutoff"`

	MkTime int64             `json:"mktime"`
	Before []trashPurgeEntry `json:"before"`
	After  []trashPurgeEntry `json:"after"`
}

// trashPurgeZones are the client timezones. POSIX timezone strings need no
// zone database: "TST-9" is nine hours ahead of UTC and "TST9" nine behind.
var trashPurgeZones = []struct {
	name, tz string
	offset   int64
}{{"utc", "UTC0", 0}, {"ahead-9h", "TST-9", 9 * 3600}, {"behind-9h", "TST9", -9 * 3600}}

func TestRBDTrashPurgeCutoffAcrossClientTimezones(t *testing.T) {
	image := experiment.Image(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Minute)
	defer cancel()
	var pools []ceph.PoolConfig
	for _, zone := range trashPurgeZones {
		pools = append(pools, ceph.PoolConfig{Name: trashPurgePool(zone.name), PGNum: 1, Application: "rbd"})
	}
	client := harness.NewRBDAdminClient(t, ctx, image, 1, pools...)
	script := func(t *testing.T, tz string, args ...string) (trashPurgeOutcome, string) {
		t.Helper()
		out := harness.ExecOutput(t, ctx, client, append([]string{"env", "TZ=" + tz, "python3", "-c", trashPurgeScript}, args...)...)
		var got trashPurgeOutcome
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return got, out
	}
	delays := map[string]int64{}
	for name, delay := range trashPurgeDelays {
		delays[name] = int64(delay / time.Second)
	}
	encoded, err := json.Marshal(delays)
	if err != nil {
		t.Fatal(err)
	}

	// Every pool gets its images in the trash before any purge, by a
	// process in UTC, so that one cutoff can be chosen for all of them.
	moved := map[string][]trashPurgeEntry{}
	var last int64
	for _, zone := range trashPurgeZones {
		pool := trashPurgePool(zone.name)
		got, out := script(t, "UTC0", "move", pool, string(encoded))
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
	// The one cutoff of all three purges. Every recorded deadline of every
	// pool must lie clear of it and of where a shifted reading puts it, with
	// the same images on either side in each pool.
	cutoff := last + int64(trashPurgeCutoff/time.Second)
	if err := trashPurgeBracket(moved, cutoff); err != nil {
		t.Fatalf("condition not established: %v", err)
	}
	t.Logf("cutoff of every purge: %d (%s)", cutoff, time.Unix(cutoff, 0).UTC().Format(time.RFC3339))

	// The purge from UTC is the control and runs first. The other purges
	// are judged only after it removed what the instant requires.
	var symptoms []string
	for _, zone := range trashPurgeZones {
		pool := trashPurgePool(zone.name)
		got, out := script(t, zone.tz, "purge", pool, fmt.Sprint(cutoff))
		t.Logf("%s: %s", zone.name, out)
		if got.UTCOffset != zone.offset || got.Cutoff != cutoff || got.MkTime != cutoff-zone.offset || !slices.Equal(got.Before, moved[pool]) {
			t.Fatalf("%s: wrong timezone, cutoff or initial trash", pool)
		}
		shifted, err := judgeTrashPurge(zone.offset, cutoff, got.MkTime, got.Before, got.After)
		if err != nil {
			t.Fatal(err)
		}
		if shifted {
			symptoms = append(symptoms, fmt.Sprintf("%s retained the set for a %+d h shift", zone.name, -zone.offset/3600))
		}
	}
	experiment.Report(t, "rbd_trash_purge_timezone", image, symptoms)
}

func trashPurgePool(zone string) string { return "tc-trash-purge-" + zone }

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

// trashPurgeEntry is one image in a pool's trash, with its deadline in
// seconds since the epoch.
type trashPurgeEntry struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Deadline int64  `json:"deadline"`
}

// Compare the complete entries, including IDs and deadlines. The Python
// listing is sorted by image name before and after every purge.
func judgeTrashPurge(offset, cutoff, mktime int64, before, after []trashPurgeEntry) (bool, error) {
	if mktime != cutoff-offset || len(before) != 4 {
		return false, fmt.Errorf("invalid cutoff conversion or initial trash")
	}
	kept := func(at int64) []trashPurgeEntry {
		var entries []trashPurgeEntry
		for _, entry := range before {
			if entry.Deadline > at {
				entries = append(entries, entry)
			}
		}
		return entries
	}
	instant, local := kept(cutoff), kept(mktime)
	if len(instant) != 2 || offset != 0 && slices.Equal(instant, local) {
		return false, fmt.Errorf("deadlines do not distinguish cutoff readings")
	}
	if slices.Equal(after, instant) {
		return false, nil
	}
	if offset != 0 && slices.Equal(after, local) {
		return true, nil
	}
	return false, fmt.Errorf("UTC offset %d: retained %v, expected %v by instant or %v by local reading", offset, after, instant, local)
}
