package sync_lease_lapse

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLapse(t *testing.T) {
	start := time.Unix(100, 0)
	r := &round{Shards: map[int]string{1: "new"}, Waiting: start, Resumed: start.Add(36 * time.Second)}
	missing := []string{"bucket"}
	lag := shardLag{Shard: 1, Source: "new", Destination: "old"}
	behind := progress{Missing: missing, Behind: []shardLag{lag}}
	passed := &shardTrace{LostInBatch: 1, Marker: "new"}
	canceled := shardRead{Start: start.Add(-time.Second), End: r.Resumed.Add(time.Second), Canceled: true}
	for name, c := range map[string]struct {
		trace         *shardTrace
		after         progress
		lost, skipped bool
	}{
		"skipped":                     {passed, behind, true, true},
		"recovered":                   {&shardTrace{LostInBatch: 1, Entries: []string{"new"}}, progress{}, true, false},
		"canceled then retried":       {&shardTrace{Reads: []shardRead{canceled}, Entries: []string{"new"}}, progress{}, true, false},
		"canceled without a retry":    {&shardTrace{Reads: []shardRead{canceled}}, progress{}, false, false},
		"canceled at another time":    {&shardTrace{Reads: []shardRead{{Start: start, End: start, Canceled: true}}, Entries: []string{"new"}}, progress{}, false, false},
		"no trace":                    {nil, behind, false, false},
		"lost before a read":          {&shardTrace{LostAtStart: 1}, progress{}, false, false},
		"lost in an unclear place":    {&shardTrace{LostInBatch: 1, LostOther: 1}, progress{}, false, false},
		"no shard is behind":          {passed, progress{Missing: missing}, true, false},
		"no object is missing":        {passed, progress{Behind: []shardLag{lag}}, true, false},
		"the source has moved on":     {passed, progress{Missing: missing, Behind: []shardLag{{Shard: 1, Source: "other"}}}, true, false},
		"one shard has another fault": {passed, progress{Missing: missing, Behind: []shardLag{lag, {Shard: 2, Source: "other"}}}, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			traces := map[int]*shardTrace{1: c.trace}
			shards, err := lostDuringRead(r, traces)
			if (err == nil) != c.lost || c.lost && !slices.Equal(shards, []int{1}) {
				t.Errorf("lost during a read: shards %v, %v", shards, err)
			}
			if got := c.after.onlySkippedEntries(r, traces); got != c.skipped {
				t.Errorf("only skipped entries: %t", got)
			}
		})
	}
	if !(progress{}).caughtUp() || behind.caughtUp() || (progress{Missing: missing}).caughtUp() || (progress{Behind: []shardLag{lag}}).caughtUp() {
		t.Error("caughtUp is wrong")
	}
}

func TestControls(t *testing.T) {
	from := time.Unix(100, 0)
	r := &round{Waiting: from, Resumed: from.Add(8 * time.Second), Shards: map[int]string{1: "new"}}
	held := []shardRead{{Start: from.Add(-time.Second), End: r.Resumed.Add(time.Second)}}
	for name, c := range map[string]struct {
		trace       *shardTrace
		idle, short bool
	}{
		"lost before a read":          {&shardTrace{LostAtStart: 1}, true, false},
		"waited with its lease":       {&shardTrace{Reads: held}, false, true},
		"waited and lost its lease":   {&shardTrace{Reads: held, LostAtStart: 1}, true, false},
		"neither waited nor lost it":  {&shardTrace{}, false, false},
		"lost it also inside a batch": {&shardTrace{Reads: held, LostAtStart: 1, LostInBatch: 1}, false, false},
		"no trace":                    {nil, false, false},
	} {
		traces := map[int]*shardTrace{1: c.trace}
		if err := checkIdleControl(r, traces); (err == nil) != c.idle {
			t.Errorf("%s: idle control: %v", name, err)
		}
		if err := checkShortControl(r, traces); (err == nil) != c.short {
			t.Errorf("%s: short control: %v", name, err)
		}
	}
}

func TestCanceledPass(t *testing.T) {
	log := `2026-11-10T04:16:16.396+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[1]: shard_id=1 sync_marker=
2026-11-10T04:17:06.912+0000 7f337ccd0640 10 RGW-SYNC:data:sync:shard[1]: incremental sync failed (retcode=-125)
2026-11-10T04:17:22.960+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[1]: shard_id=1 sync_marker=
2026-11-10T04:17:22.962+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[1]: shard_id=1 log_entry: 000:512:time:bucket`
	tr := readShardTraces(log, time.Time{})[1]
	r := &round{Waiting: clockTime(t, "04:16:28.000"), Resumed: clockTime(t, "04:17:06.000")}
	if !tr.lostDuringRead(r, "000:512") || tr.lostDuringRead(r, "000:656") {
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

func TestIsMissing(t *testing.T) {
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
			got, err := isMissing(tc.status, []byte(tc.body), []byte("expected"), tc.err)
			if got != tc.missing || (err != nil) != tc.fail {
				t.Fatalf("missing=%v err=%v", got, err)
			}
		})
	}
}

func TestLagRequiresCompleteShards(t *testing.T) {
	const source = `[{"marker":"a"},{"marker":"b"}]`
	const prefix = `{"sync_status":{"info":{"num_shards":2},"markers":[`
	const first = `{"key":0,"val":{"marker":"a"}}`
	const last = `{"key":1,"val":{"marker":""}}`
	for _, bad := range []string{first, first + "," + first, first + `,{"key":1,"val":{}}`, first + `,{"key":2,"val":{"marker":"b"}}`} {
		if _, err := dataSyncLag([]byte(source), []byte(prefix+bad+`]}}`), nil); err == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	lag, err := dataSyncLag([]byte(source), []byte(prefix+last+","+first+`]}}`), nil)
	if err != nil || !slices.Equal(lag, []shardLag{{Shard: 1, Source: "b"}}) {
		t.Fatalf("lag %+v, error %v", lag, err)
	}
}

func TestCheckPaused(t *testing.T) {
	running := containerState{Running: true, Status: "running"}
	frozen := containerState{Running: true, Paused: true, Status: "paused"}
	exited := containerState{Status: "exited", ExitCode: 137}
	for _, tc := range []struct {
		name       string
		wantPaused bool
		got        containerState
		owed       bool
		err        string
	}{
		{name: "paused as asked", wantPaused: true, got: frozen, owed: true},
		{name: "resumed as asked", got: running},
		{name: "still paused after a resume", got: frozen, owed: true, err: "is paused=true (paused), want paused=false"},
		{name: "not paused after a pause", wantPaused: true, got: running, err: "is paused=false (running), want paused=true"},
		// Docker rejects the unpause of a container that exited and
		// reports it as neither running nor paused.
		{name: "exited before a resume", got: exited, err: "condition not established: the gateway container of zone destination is not running (exited, exit code 137)"},
		{name: "exited before a pause", wantPaused: true, got: exited, err: "condition not established: the gateway container of zone destination is not running (exited, exit code 137)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owed, err := checkPaused("destination", tc.wantPaused, tc.got)
			if owed != tc.owed {
				t.Errorf("owed %t, want %t", owed, tc.owed)
			}
			if tc.err == "" && err != nil || tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)) {
				t.Errorf("error %v, want %q", err, tc.err)
			}
		})
	}
}

// The lines are as a Tentacle 20.2.4 gateway logged them with debug_rgw_sync
// at 20. Shard 82 found its lease lost inside the batch it had read and went
// on from the source's newest marker without starting its entry; shard 104
// lost its lease before a read, ended, took the lease again and synced its
// entry; shard 7 was idle.
const tentacleLog = `2026-11-10T04:16:16.396+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[82]: read error repo, got 0 entries
2026-11-10T04:16:16.396+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[82]: shard_id=82 sync_marker=
2026-11-10T04:16:16.397+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[7]: shard_id=7 sync_marker=
2026-11-10T04:16:16.440+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[7]: shard_id=7 sync_marker= next_marker= truncated=0
2026-11-10T04:17:06.875+0000 7f337ccd0640  1 RGW-SYNC:data:sync:shard[104]: lease is lost, abort
2026-11-10T04:17:06.912+0000 7f337ccd0640 10 RGW-SYNC:data:sync:shard[104]: incremental sync failed (retcode=-125)
2026-11-10T04:17:06.913+0000 7f337ccd0640  1 RGW-SYNC:data:sync:shard[82]: lease is lost, abort
2026-11-10T04:17:06.913+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[82]: shard_id=82 sync_marker= next_marker= truncated=0
2026-11-10T04:17:06.914+0000 7f337ccd0640  1 RGW-SYNC:meta:shard[7]: lease is lost, abort
2026-11-10T04:17:16.396+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[82]: shard_id=82 sync_marker=00000000000000000000:00000000000000000512
2026-11-10T04:17:16.438+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[82]: shard_id=82 sync_marker=00000000000000000000:00000000000000000512 next_marker= truncated=0
2026-11-10T04:17:22.959+0000 7f337ccd0640 10 RGW-SYNC:data:sync:shard[104]: took lease
2026-11-10T04:17:22.960+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[104]: shard_id=104 sync_marker=
2026-11-10T04:17:22.961+0000 7f337ccd0640  1 RGW-SYNC:data:sync:shard[104]: incremental sync on tc-lease-three:cfb607dc-2ce0-490c-b69b-229425f1b36d.4199.3:0shard: 104on gen 0
2026-11-10T04:17:22.961+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[104]: shard_id=104 log_entry: 00000000000000000000:00000000000000000656:2026-11-10T04:16:03.753565+0000:tc-lease-three:cfb607dc-2ce0-490c-b69b-229425f1b36d.4199.3:0
2026-11-10T04:17:22.962+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[104]:entry[tc-lease-three:cfb607dc-2ce0-490c-b69b-229425f1b36d.4199.3:0[0]]: sync finished
2026-11-10T04:17:23.050+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[104]: shard_id=104 sync_marker= next_marker= truncated=0
2026-11-10T04:17:43.050+0000 7f337ccd0640 20 RGW-SYNC:data:sync:shard[104]: shard_id=104 sync_marker=00000000000000000000:00000000000000000656
`

func clockTime(t *testing.T, clock string) time.Time {
	t.Helper()
	at, err := time.Parse("2006-01-02T15:04:05.000-0700", "2026-11-10T"+clock+"+0000")
	if err != nil {
		t.Fatal(err)
	}
	return at
}

func TestShardTracesTellALeaseLostInABatchFromOneLostBeforeARead(t *testing.T) {
	traces := readShardTraces(tentacleLog, clockTime(t, "04:16:00.000"))
	if len(traces) != 3 {
		t.Fatalf("shards %v", traces)
	}
	const newest82, newest104 = "00000000000000000000:00000000000000000512", "00000000000000000000:00000000000000000656"
	skipped, synced, idle := traces[82], traces[104], traces[7]
	if skipped.LostInBatch != 1 || skipped.LostAtStart != 0 || skipped.LostOther != 0 || len(skipped.Entries) != 0 || skipped.Marker != newest82 || len(skipped.Reads) != 2 {
		t.Fatalf("shard 82: %+v", skipped)
	}
	if synced.LostInBatch != 0 || synced.LostAtStart != 1 || synced.LostOther != 0 || !slices.Equal(synced.Entries, []string{newest104}) || synced.Marker != newest104 {
		t.Fatalf("shard 104: %+v", synced)
	}
	// The metadata sync shard of the same number is another log.
	if idle.LostInBatch+idle.LostAtStart+idle.LostOther != 0 || len(idle.Reads) != 1 {
		t.Fatalf("shard 7: %+v", idle)
	}
	// Shard 82's read was held from before the freeze until after it; shard
	// 7's ended before.
	from, to := clockTime(t, "04:16:28.000"), clockTime(t, "04:17:06.000")
	if !skipped.held(from, to) || idle.held(from, to) || synced.held(from, to) || (*shardTrace)(nil).held(from, to) {
		t.Fatalf("held: 82 %v, 7 %v, 104 %v", skipped.held(from, to), idle.held(from, to), synced.held(from, to))
	}

	// The signature needs every part: the lease lost inside a batch, the
	// read position at the source's newest marker, the entry never started
	// and the stored marker behind.
	if !skipped.skippedBatch(newest82, "") {
		t.Fatal("shard 82 does not show the skipped batch")
	}
	for name, got := range map[string]bool{
		"stored marker caught up":       skipped.skippedBatch(newest82, newest82),
		"source without a marker":       skipped.skippedBatch("", ""),
		"read position behind":          skipped.skippedBatch("00000000000000000000:00000000000000000600", ""),
		"lease lost before a read":      synced.skippedBatch(newest104, ""),
		"no lines of the shard":         (*shardTrace)(nil).skippedBatch(newest82, ""),
		"entry of the marker started":   (&shardTrace{LostInBatch: 1, Marker: newest82, Entries: []string{newest82}}).skippedBatch(newest82, ""),
		"lease never lost in the batch": (&shardTrace{Marker: newest82}).skippedBatch(newest82, ""),
	} {
		if got {
			t.Errorf("%s: reported as a skipped batch", name)
		}
	}
}

func TestShardTracesStartAtTheGivenTime(t *testing.T) {
	traces := readShardTraces(tentacleLog, clockTime(t, "04:17:10.000"))
	if got := traces[82]; got == nil || got.LostInBatch != 0 || len(got.Reads) != 1 || traces[7] != nil {
		t.Fatalf("shards %+v, 82 %+v", traces, traces[82])
	}
	// A lost lease that nothing follows, and two in a row, are counted apart.
	open := "2026-11-10T04:17:06.913+0000 7f337ccd0640  1 RGW-SYNC:data:sync:shard[5]: lease is lost, abort\n"
	if got := readShardTraces(strings.Repeat(open, 2), time.Time{})[5]; got.LostOther != 2 || got.LostInBatch != 0 || got.LostAtStart != 0 {
		t.Fatalf("open losses %+v", got)
	}
	// A frame header before the time does not hide a line.
	if got := readShardTraces("\x02\x00\x00\x00\x00\x00\x00\x62"+open, time.Time{})[5]; got == nil || got.LostOther != 1 {
		t.Fatalf("framed line %+v", got)
	}
}

func TestShardLinesKeepTheLastLinesOfOneShard(t *testing.T) {
	lines := shardLines(tentacleLog, 104, 3)
	if len(lines) != 3 || !strings.Contains(lines[0], "sync finished") || !strings.HasSuffix(lines[2], "shard_id=104 sync_marker=00000000000000000000:00000000000000000656") {
		t.Fatalf("lines %q", lines)
	}
	// Shard 7's data sync line, not the metadata sync shard of that number.
	if lines := shardLines(tentacleLog, 7, 10); len(lines) != 2 || strings.Contains(strings.Join(lines, ""), "meta") {
		t.Fatalf("shard 7 lines %q", lines)
	}
}
