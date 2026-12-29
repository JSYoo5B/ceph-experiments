package sync_lease_lapse_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestJudgeLapse(t *testing.T) {
	start := time.Unix(100, 0)
	round := &leaseLapseRound{Shards: map[int]string{1: "new"}, Frozen: start, Resumed: start.Add(36 * time.Second)}
	missed := []string{"bucket"}
	lag := []RGWShardLag{{Shard: 1, Source: "new", Destination: "old"}}
	stalled := leaseLapseSeen{Missing: missed, Behind: lag}
	passed := &shardTrace{LostInBatch: 1, Marker: "new"}
	canceled := shardRead{Start: start.Add(-time.Second), End: round.Resumed.Add(time.Second), Canceled: true}
	for _, tc := range []struct {
		name           string
		trace          *shardTrace
		seen           leaseLapseSeen
		caughtUp, fail bool
	}{
		{"skipped", passed, stalled, false, false},
		{"recovered", &shardTrace{LostInBatch: 1, Entries: []string{"new"}}, leaseLapseSeen{}, true, false},
		{"canceled then retried", &shardTrace{Reads: []shardRead{canceled}, Entries: []string{"new"}}, leaseLapseSeen{}, true, false},
		{"no retry", &shardTrace{Reads: []shardRead{canceled}}, leaseLapseSeen{}, true, true},
		{"unrelated cancellation", &shardTrace{Reads: []shardRead{{Start: start, End: start, Canceled: true}}, Entries: []string{"new"}}, leaseLapseSeen{}, true, true},
		{"no trace", nil, stalled, false, true},
		{"idle loss", &shardTrace{LostAtStart: 1}, leaseLapseSeen{}, true, true},
		{"ambiguous loss", &shardTrace{LostInBatch: 1, LostOther: 1}, leaseLapseSeen{}, true, true},
		{"missing marker evidence", passed, leaseLapseSeen{Missing: missed}, false, true},
		{"no missing object", passed, leaseLapseSeen{Behind: lag}, false, true},
		{"observation error", passed, leaseLapseSeen{Missing: missed, Behind: lag, Err: "read failed"}, false, true},
		{"stale source", passed, leaseLapseSeen{Missing: missed, Behind: []RGWShardLag{{Shard: 1, Source: "other"}}}, false, true},
		{"another fault", passed, leaseLapseSeen{Missing: missed, Behind: append(slices.Clone(lag), RGWShardLag{Shard: 2, Source: "other"})}, false, true},
		{"deadline without evidence", passed, leaseLapseSeen{}, false, true},
		{"contradictory catch-up", passed, stalled, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			traces := map[int]*shardTrace{1: tc.trace}
			skipped, err := skippedShards(round, traces, tc.seen, tc.caughtUp)
			if (err != nil) != tc.fail || err == nil && (tc.caughtUp && len(skipped) != 0 || !tc.caughtUp && !slices.Equal(skipped, []int{1})) {
				t.Fatalf("skipped %v, error %v", skipped, err)
			}
			outcome := lapseOutcome{Round: round, Traces: traces, Seen: tc.seen, CaughtUp: tc.caughtUp}
			if !tc.caughtUp {
				outcome.Recovery = &lapseRecovery{CaughtUp: true}
			}
			symptoms, err := judgeLapse(outcome)
			if (err != nil) != tc.fail || (len(symptoms) == 1) != (!tc.fail && !tc.caughtUp) {
				t.Fatalf("symptoms %q, error %v", symptoms, err)
			}
		})
	}
}

func TestJudgeLapseRequiresTheRecovery(t *testing.T) {
	start := time.Unix(100, 0)
	round := &leaseLapseRound{Shards: map[int]string{1: "new"}, Frozen: start, Resumed: start.Add(36 * time.Second)}
	skipped := map[int]*shardTrace{1: {LostInBatch: 1, Marker: "new"}}
	stalled := leaseLapseSeen{Missing: []string{"bucket"}, Behind: []RGWShardLag{{Shard: 1, Source: "new", Destination: "old"}}}
	for name, tc := range map[string]struct {
		outcome lapseOutcome
		want    string
	}{
		"no restart":          {lapseOutcome{Seen: stalled}, "was not restarted"},
		"still behind":        {lapseOutcome{Seen: stalled, Recovery: &lapseRecovery{Seen: stalled}}, "restart did not restore replication"},
		"contradictory":       {lapseOutcome{Seen: stalled, Recovery: &lapseRecovery{Seen: stalled, CaughtUp: true}}, "restart did not restore replication"},
		"unnecessary restart": {lapseOutcome{CaughtUp: true, Recovery: &lapseRecovery{CaughtUp: true}}, "although the destination had caught up"},
	} {
		tc.outcome.Round, tc.outcome.Traces = round, skipped
		if symptoms, err := judgeLapse(tc.outcome); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %q, %v, want an error containing %q", name, symptoms, err, tc.want)
		}
	}
}

func TestLagRequiresCompleteShards(t *testing.T) {
	const source = `[{"marker":"a"},{"marker":"b"}]`
	const prefix = `{"sync_status":{"info":{"num_shards":2},"markers":[`
	const first = `{"key":0,"val":{"marker":"a"}}`
	const last = `{"key":1,"val":{"marker":""}}`
	for _, bad := range []string{first, first + "," + first, first + `,{"key":1,"val":{}}`, first + `,{"key":2,"val":{"marker":"b"}}`} {
		if _, err := RGWDataSyncLag([]byte(source), []byte(prefix+bad+`]}}`), nil); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	lag, err := RGWDataSyncLag([]byte(source), []byte(prefix+last+","+first+`]}}`), nil)
	if err != nil || !slices.Equal(lag, []RGWShardLag{{Shard: 1, Source: "b"}}) {
		t.Fatalf("lag %+v, error %v", lag, err)
	}
}

func TestCheckControl(t *testing.T) {
	from := time.Unix(100, 0)
	to := from.Add(8 * time.Second)
	read := []shardRead{{Start: from.Add(-time.Second), End: to.Add(time.Second)}}
	for _, tc := range []struct {
		name, control  string
		trace          *shardTrace
		caughtUp, fail bool
	}{
		{"idle", "idle", &shardTrace{LostAtStart: 1}, true, false},
		{"short", "short", &shardTrace{Reads: read}, true, false},
		{"idle never lost", "idle", &shardTrace{}, true, true},
		{"idle lost inside batch", "idle", &shardTrace{LostAtStart: 1, LostInBatch: 1}, true, true},
		{"idle lag", "idle", &shardTrace{LostAtStart: 1}, false, true},
		{"short lag", "short", &shardTrace{Reads: read}, false, true},
		{"short lease lost", "short", &shardTrace{Reads: read, LostAtStart: 1}, true, true},
		{"short no wait", "short", &shardTrace{}, true, true},
		{"short no trace", "short", nil, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			round := &leaseLapseRound{Name: tc.control, Frozen: from, Resumed: to, Shards: map[int]string{1: "new"}}
			err := checkControl(round, map[int]*shardTrace{1: tc.trace}, leaseLapseSeen{}, tc.caughtUp)
			if (err != nil) != tc.fail {
				t.Fatalf("error %v", err)
			}
		})
	}
}

func TestCanceledPass(t *testing.T) {
	log := `2026-11-10T04:16:16.396+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[1]: shard_id=1 sync_marker=
2026-11-10T04:17:06.912+0000 7f337ccd0640 10 RGW-SYNC:data:sync:shard[1]: incremental sync failed (retcode=-125)
2026-11-10T04:17:22.960+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[1]: shard_id=1 sync_marker=
2026-11-10T04:17:22.962+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[1]: shard_id=1 log_entry: 000:512:time:bucket`
	tr := readShardTraces(log, time.Time{})[1]
	round := &leaseLapseRound{Frozen: leaseLapseTime(t, "04:16:28.000"), Resumed: leaseLapseTime(t, "04:17:06.000")}
	if !tr.triggered(round, "000:512") || tr.triggered(round, "000:656") {
		t.Fatalf("trace %+v", tr)
	}
}

func TestSampleWindow(t *testing.T) {
	deadline := time.Unix(180, 0)
	for _, tc := range []struct {
		name                       string
		start, finish              time.Duration
		done, ready, expired, fail bool
	}{
		{"on time", -time.Second, 0, true, true, false, false},
		{"still polling", -time.Second, -time.Millisecond, false, false, false, false},
		{"lag straddles deadline", -time.Second, time.Second, false, false, false, false},
		{"late success", -time.Second, time.Second, true, false, false, true},
		{"confirmed lag", 0, time.Second, false, false, true, false},
		{"late recovery", time.Second, 2 * time.Second, true, false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ready, expired, err := sampleWindow(deadline.Add(tc.start), deadline.Add(tc.finish), deadline, tc.done)
			if ready != tc.ready || expired != tc.expired || (err != nil) != tc.fail {
				t.Fatalf("ready %v expired %v error %v", ready, expired, err)
			}
		})
	}
}

func TestMissingObject(t *testing.T) {
	for _, tc := range []struct {
		name          string
		status        int
		body          string
		err           error
		missing, fail bool
	}{
		{"match", 200, "expected", nil, false, false},
		{"missing", 404, "<Error><Code>NoSuchKey</Code></Error>", nil, true, false},
		{"bucket", 404, "<Error><Code>NoSuchBucket</Code></Error>", nil, false, true},
		{"unknown", 404, "", nil, false, true},
		{"denied", 403, "", nil, false, true},
		{"unavailable", 503, "", nil, false, true},
		{"wrong bytes", 200, "other", nil, false, true},
		{"read failed", 404, "<Error><Code>NoSuchKey</Code></Error>", fmt.Errorf("partial"), false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := missingObject(tc.status, []byte(tc.body), []byte("expected"), tc.err)
			if got != tc.missing || (err != nil) != tc.fail {
				t.Fatalf("missing=%v err=%v", got, err)
			}
		})
	}
}
