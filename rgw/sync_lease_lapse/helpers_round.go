package sync_lease_lapse

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// round is one round of writes to the source while a gateway is paused.
type round struct {
	Name, Key string
	Data      []byte
	// Started is when the round began. From Waiting to Resumed nothing changed: the
	// destination was paused, or its reads waited for the paused source.
	Started, Waiting, Resumed time.Time
	// Shards are the data log shards of the source that got entries from the writes, with
	// the newest marker of each.
	Shards map[int]string

	markersBefore []string
}

// newRound begins a round once the writes of the one before are out of the window of the
// data log and all shards of the destination read the data log again.
func (z *zones) newRound(name string) *round {
	z.lab.T.Helper()
	if since := time.Since(z.lastWrite); since < logWindow+5*time.Second {
		z.sleep(logWindow + 5*time.Second - since)
	}
	z.waitForPolling(name)
	r := &round{Name: name, Key: "late-" + name, Data: []byte("written to the source in the round " + name), Shards: map[int]string{}}
	r.markersBefore = z.sourceMarkers()
	// The log of the gateway has milliseconds.
	r.Started = time.Now().Truncate(time.Millisecond)
	return r
}

// writeObjects writes one object to each bucket of the source, which must add entries to its
// data log.
func (z *zones) writeObjects(r *round) {
	z.lab.T.Helper()
	for _, bucket := range z.buckets {
		z.put(bucket+"/"+r.Key, r.Data)
	}
	z.lastWrite = time.Now()
	for shard, marker := range z.sourceMarkers() {
		if marker != r.markersBefore[shard] {
			if marker == "" {
				z.lab.T.Fatalf("source marker disappeared for shard %d", shard)
			}
			r.Shards[shard] = marker
		}
	}
	if len(r.Shards) == 0 {
		z.lab.T.Fatalf("condition not established in round %s: the writes added no entry to the data log of the source", r.Name)
	}
}

// resumeAfter leaves everything as it is for a time and then resumes the gateway of a zone.
func (z *zones) resumeAfter(r *round, zone string, wait time.Duration) {
	z.lab.T.Helper()
	r.Waiting = time.Now()
	z.sleep(wait)
	r.Resumed = z.resume(zone)
	z.lab.T.Logf("round %s: the zone %s goes on after %s", r.Name, zone, r.Resumed.Sub(r.Waiting).Round(time.Millisecond))
}

// waitForBlockedReads waits until so many shards of the destination wait in a read of the
// data log that they have started since the given time. Each shard reads within
// rgw_data_sync_poll_interval, 20 seconds. If 100 coroutines of one manager wait for I/O
// (RGW_ASYNC_OPS_MGR_WINDOW), the manager runs no other one: no shard starts a read, and no
// lease is renewed.
func (z *zones) waitForBlockedReads(since time.Time, count int) {
	z.lab.T.Helper()
	since = since.Truncate(time.Millisecond)
	waiting, err := harness.Poll(z.lab.Ctx, 50*time.Second, 20*time.Second, 2*time.Second, func(context.Context) (int, bool, error) {
		waiting := 0
		for _, trace := range readShardTraces(z.destinationLog(), since) {
			if n := len(trace.Reads); n > 0 && trace.Reads[n-1].End.IsZero() {
				waiting++
			}
		}
		return waiting, waiting >= count, nil
	})
	if err != nil {
		z.lab.T.Fatalf("condition not established: %d shards of the destination wait in a read of the data log, fewer than %d: %v", waiting.Value, count, err)
	}
	z.lab.T.Logf("%d shards of the destination wait in a read of the data log", waiting.Value)
}

// waitForPolling waits until every shard of the destination has started a read of the data
// log since the call. A shard that ended on a lost lease reads again only after it has taken
// its lease anew.
func (z *zones) waitForPolling(round string) {
	z.lab.T.Helper()
	since := time.Now().Truncate(time.Millisecond)
	shards := len(z.sourceMarkers())
	silent, err := harness.Poll(z.lab.Ctx, 4*time.Minute, 30*time.Second, 2*time.Second, func(context.Context) ([]int, bool, error) {
		traces := readShardTraces(z.destinationLog(), since)
		var silent []int
		for shard := range shards {
			if trace := traces[shard]; trace == nil || len(trace.Reads) == 0 {
				silent = append(silent, shard)
			}
		}
		return silent, len(silent) == 0, nil
	})
	if err != nil {
		log := z.destinationLog()
		var tails []string
		for _, shard := range silent.Value[:min(len(silent.Value), 3)] {
			tails = append(tails, fmt.Sprintf("shard %d:\n%s", shard, strings.Join(shardLines(log, shard, 8), "\n")))
		}
		z.lab.T.Fatalf("condition not established in round %s: the shards %v of the destination read nothing from the data log in 4m0s: %v\n%s", round, silent.Value, err, strings.Join(tails, "\n"))
	}
	z.lab.T.Logf("round %s: every one of the %d shards of the destination read the data log within %s", round, shards, time.Since(since).Round(time.Millisecond))
}

// requireIdleControl pauses only the destination, whose shards then find their leases lost
// before they read. It must catch up.
func (z *zones) requireIdleControl(wait time.Duration) {
	z.lab.T.Helper()
	r := z.newRound("idle")
	z.pause("destination")
	z.writeObjects(r)
	z.resumeAfter(r, "destination", wait)
	z.requireControl(r, checkIdleControl)
}

// requireShortControl lets the reads of the destination wait for the source for less than
// the lease. It must catch up without a lost lease.
func (z *zones) requireShortControl(wait time.Duration) {
	z.lab.T.Helper()
	r := z.newRound("short")
	z.pause("destination")
	z.writeObjects(r)
	z.pause("source")
	running := z.resume("destination")
	z.waitForBlockedReads(running, 100)
	z.resumeAfter(r, "source", wait)
	z.requireControl(r, checkShortControl)
}

func (z *zones) requireControl(r *round, check func(*round, map[int]*shardTrace) error) {
	z.lab.T.Helper()
	after := z.waitForCatchUp(r, 2*time.Minute)
	traces := z.readTraces(r, after)
	if !after.caughtUp() {
		z.lab.T.Fatalf("control not established: round %s: the destination is behind: %s", r.Name, after)
	}
	if err := check(r, traces); err != nil {
		z.lab.T.Fatalf("control not established: round %s: %v", r.Name, err)
	}
	z.requireSameProcesses(r)
}
