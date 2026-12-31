package sync_lease_lapse

import (
	"context"
	"fmt"
	"time"
)

// progress is how far the destination has come after a round: the buckets without the object
// of the round, and the shards of the round whose stored marker is not that of the source.
type progress struct {
	Missing []string
	Behind  []shardLag
	// Took is the time from the resume, or from the restart, to this look.
	Took time.Duration
}

func (p progress) caughtUp() bool { return len(p.Missing) == 0 && len(p.Behind) == 0 }

func (p progress) String() string {
	return fmt.Sprintf("after %s: objects missing in %v; shards behind %+v", p.Took, p.Missing, p.Behind)
}

func (z *zones) readProgress(ctx context.Context, r *round) (progress, error) {
	missing, err := z.missingObjects(ctx, r.Key, r.Data)
	if err != nil {
		return progress{}, err
	}
	datalog, err := z.lab.Realm.ZoneAdmin(ctx, "source", "datalog", "status")
	if err != nil {
		return progress{}, err
	}
	stored, err := z.lab.Realm.ZoneAdmin(ctx, "destination", "data", "sync", "status", "--source-zone=source")
	if err != nil {
		return progress{}, err
	}
	lag, err := dataSyncLag(datalog, stored, r.Shards)
	if err != nil {
		return progress{}, err
	}
	p := progress{Missing: missing}
	for _, shard := range lag {
		if _, ok := r.Shards[shard.Shard]; ok {
			p.Behind = append(p.Behind, shard)
		}
	}
	return p, nil
}

// waitForCatchUp looks at the destination every five seconds until it has caught up, for at
// most bound after the resume. It returns the last look.
func (z *zones) waitForCatchUp(r *round, bound time.Duration) progress {
	z.lab.T.Helper()
	return z.pollProgress(r, r.Resumed, bound, false)
}

// requireRestartRepairs restarts the gateway of the destination, which must then catch up.
func (z *zones) requireRestartRepairs(r *round, bound time.Duration) {
	z.lab.T.Helper()
	after := z.pollProgress(r, z.restartDestination(), bound, true)
	z.lab.T.Logf("round %s, restart of the destination: %s", r.Name, after)
	if now := z.gatewayPIDs(); now["source"] != z.pids["source"] || now["destination"] == z.pids["destination"] {
		z.lab.T.Fatalf("unexpected gateway processes after restart: %v", now)
	}
	if !after.caughtUp() {
		z.lab.T.Fatalf("restart did not restore replication: %s", after)
	}
}

// pollProgress is waitForCatchUp from another time on. A gateway that is restarting may
// refuse requests for a while, but the last look must be complete.
func (z *zones) pollProgress(r *round, since time.Time, bound time.Duration, restarting bool) progress {
	z.lab.T.Helper()
	// The deadline is not that of the context of a look: ZoneAdmin derives the timeout of
	// its command from the context, and the last moment of the wait can end a healthy one.
	deadline := since.Add(bound)
	for {
		started := time.Now()
		look, cancel := context.WithTimeout(z.lab.Ctx, time.Minute)
		p, readErr := z.readProgress(look, r)
		lookErr := look.Err()
		cancel()
		finished := time.Now()
		if lookErr != nil {
			z.lab.T.Fatal(lookErr)
		}
		if readErr != nil && !restarting {
			z.lab.T.Fatal(readErr)
		}
		ready, expired, err := sampleWindow(started, finished, deadline, readErr == nil && p.caughtUp())
		if err != nil {
			z.lab.T.Fatal(err)
		}
		if ready || expired {
			if readErr != nil {
				z.lab.T.Fatal(readErr)
			}
			p.Took = finished.Sub(since).Round(time.Millisecond)
			return p
		}
		z.sleep(min(5*time.Second, max(0, time.Until(deadline))))
	}
}

// sampleWindow decides about one look at the destination. Only a complete look before the
// deadline proves that it caught up in time. To prove that it is still behind, a look must
// have started at the deadline or later, even if the one before straddled it.
func sampleWindow(start, finish, deadline time.Time, done bool) (ready, expired bool, err error) {
	if done && finish.After(deadline) {
		return false, false, fmt.Errorf("catch-up at deadline is ambiguous")
	}
	return done, !start.Before(deadline), nil
}

// onlySkippedEntries reports whether objects are missing and each shard that is behind has
// skipped the entries that it had read when it found its lease lost.
func (p progress) onlySkippedEntries(r *round, traces map[int]*shardTrace) bool {
	for _, lag := range p.Behind {
		if r.Shards[lag.Shard] != lag.Source || !traces[lag.Shard].skippedBatch(lag.Source, lag.Destination) {
			return false
		}
	}
	return len(p.Missing) > 0 && len(p.Behind) > 0
}
