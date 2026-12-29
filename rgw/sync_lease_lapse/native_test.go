package sync_lease_lapse_test

import (
	"bytes"
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const (
	// leaseLapsePeriod is the sync lease period of a fixture gateway
	// (rgw_sync_lease_period). A freeze of leaseLapseFreeze outlasts it;
	// one of leaseLapseShortFreeze does not.
	leaseLapsePeriod      = 30 * time.Second
	leaseLapseFreeze      = leaseLapsePeriod + 6*time.Second
	leaseLapseShortFreeze = 8 * time.Second
)

// TestMultiClusterRGWDataSyncAfterSyncLeaseLapse reports whether the
// destination's data sync passes the data log entries of a batch it read when
// its sync lease lapsed while the source did not answer.
func TestMultiClusterRGWDataSyncAfterSyncLeaseLapse(t *testing.T) {
	// Given two zones in which the destination learns of new objects only from
	// the source's data log. As controls, the destination catches up after its
	// own gateway was frozen for longer than the lease period with idle shards,
	// and after its reads waited for the source's frozen gateway for less than
	// the lease period.
	lab := harness.Start(t)
	l := newLeaseLapse(t, lab)
	l.requireCaughtUp(l.freezeDestination("idle", leaseLapseFreeze))
	l.requireCaughtUp(l.freezeSource("short", leaseLapseShortFreeze))

	// When the destination's reads of the source's data log wait for longer
	// than the lease period, so that a shard finds its lease lost inside the
	// batch it then gets.
	lapse := l.freezeSource("lapse", leaseLapseFreeze)
	outcome := l.observeLapse(lapse, 3*time.Minute)

	// Then an affected destination passes the batch and lacks its objects until
	// its gateway restarts, and a correct one catches up by itself.
	lab.Report(judgeLapse(outcome))
}

// requireCaughtUp requires that the destination catches up within two minutes
// after a control round and that its shards lost their leases as the round
// intends.
func (l *leaseLapse) requireCaughtUp(round *leaseLapseRound) {
	l.t.Helper()
	seen, took, ok := l.catchUp(round, 2*time.Minute)
	traces := l.traces(round)
	l.logRound(round, traces, seen, took)
	if err := checkControl(round, traces, seen, ok); err != nil {
		l.t.Fatal(err)
	}
	l.requireSameProcesses(round.Name)
}

// observeLapse looks at the destination until it has caught up or bound has
// passed since the source answered again. If the destination stayed behind on
// skipped batches, it also observes the destination after a restart of its
// gateway.
func (l *leaseLapse) observeLapse(round *leaseLapseRound, bound time.Duration) lapseOutcome {
	l.t.Helper()
	o := lapseOutcome{Round: round}
	o.Seen, o.Took, o.CaughtUp = l.catchUp(round, bound)
	o.Traces = l.traces(round)
	l.logRound(round, o.Traces, o.Seen, o.Took)
	var inBatch []int
	for shard, marker := range round.Shards {
		if o.Traces[shard].triggered(round, marker) {
			inBatch = append(inBatch, shard)
		}
	}
	slices.Sort(inBatch)
	l.t.Logf("round %s: the shards %v of %d changed ones found their sync lease lost inside a batch", round.Name, inBatch, len(round.Shards))
	l.requireSameProcesses(round.Name)
	if _, err := skippedShards(round, o.Traces, o.Seen, o.CaughtUp); err != nil {
		l.t.Fatal(err)
	}
	if !o.CaughtUp {
		l.requireNoSyncErrors()
		o.Recovery = l.restartDestination(round)
	}
	return o
}

func (l *leaseLapse) logRound(round *leaseLapseRound, traces map[int]*shardTrace, seen leaseLapseSeen, took time.Duration) {
	l.t.Helper()
	l.t.Logf("round %s, %s after a wait of %s: %s\n%s", round.Name, took, round.Resumed.Sub(round.Frozen).Round(time.Millisecond), seen, leaseLapseShards(round, traces))
}

// requireNoSyncErrors requires that the destination recorded no sync error,
// which would be another reason to stay behind.
func (l *leaseLapse) requireNoSyncErrors() {
	l.t.Helper()
	errors, err := l.realm.ZoneAdmin(l.ctx, "destination", "sync", "error", "list")
	if err != nil || !json.Valid(errors) || bytes.Contains(errors, []byte(`"error_code"`)) {
		l.t.Fatalf("cannot rule out sync errors: %v", err)
	}
}

// restartDestination restarts the destination's gateway, which then reads its
// stored markers again, and observes for up to five minutes whether the
// destination catches up.
func (l *leaseLapse) restartDestination(round *leaseLapseRound) *lapseRecovery {
	l.t.Helper()
	gateway := l.lab.Zone("destination").Gateway
	if err := gateway.Stop(l.ctx, nil); err != nil {
		l.t.Fatalf("stop the destination's gateway: %v", err)
	}
	if err := gateway.Start(l.ctx); err != nil {
		l.t.Fatalf("start the destination's gateway: %v", err)
	}
	restarted := time.Now()
	l.destination = l.lab.S3Client(gateway)
	var r lapseRecovery
	r.Seen, r.Took, r.CaughtUp = l.catchUpAfterRestart(round, restarted)
	if now := l.gatewayPIDs(); now["source"] != l.pids["source"] || now["destination"] == l.pids["destination"] {
		l.t.Fatalf("unexpected gateway processes after restart: %v", now)
	}
	return &r
}
