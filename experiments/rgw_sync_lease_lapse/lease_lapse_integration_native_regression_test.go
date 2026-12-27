package rgw_sync_lease_lapse_test

import (
	"fmt"
	"slices"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/experiment"
)

func TestMultiClusterRGWDataSyncAfterSyncLeaseLapse(t *testing.T) {
	image := experiment.Image(t)
	experiment.Report(t, "rgw_sync_lease_lapse", image, testSyncLeaseLapse(t, image))
}

func judgeLapse(round *leaseLapseRound, traces map[int]*shardTrace, seen leaseLapseSeen, caughtUp bool) ([]int, error) {
	shards := round.Shards
	triggered := false
	for id, marker := range shards {
		tr := traces[id]
		if tr == nil || marker == "" || tr.LostOther != 0 {
			return nil, fmt.Errorf("incomplete trace or marker for shard %d", id)
		}
		triggered = triggered || tr.triggered(round, marker)
	}
	if !triggered || seen.Err != "" || caughtUp != seen.done() {
		return nil, fmt.Errorf("inconclusive lapse observation: %s", seen)
	}
	if caughtUp {
		return nil, nil
	}
	if len(seen.Missing) == 0 || len(seen.Behind) == 0 {
		return nil, fmt.Errorf("object and marker evidence disagree: %s", seen)
	}
	var skipped []int
	for _, lag := range seen.Behind {
		if shards[lag.Shard] != lag.Source || !skippedBatch(traces[lag.Shard], lag.Source, lag.Destination) {
			return nil, fmt.Errorf("shard %d lacks skipped batch evidence: %s", lag.Shard, seen)
		}
		skipped = append(skipped, lag.Shard)
	}
	return skipped, nil
}

// A canceled incremental sync by itself is ambiguous. Require a read
// spanning the whole stall and a retry that processes the pending entry.
func (tr *shardTrace) canceledDuring(round *leaseLapseRound) bool {
	for _, r := range tr.Reads {
		if r.Canceled && r.Start.Before(round.Frozen) && r.End.After(round.Resumed) {
			return true
		}
	}
	return false
}

func (tr *shardTrace) triggered(round *leaseLapseRound, marker string) bool {
	return tr != nil && (tr.LostInBatch > 0 || (tr.canceledDuring(round) && slices.Contains(tr.Entries, marker)))
}

func judgeControl(round *leaseLapseRound, traces map[int]*shardTrace, seen leaseLapseSeen, caughtUp bool) (int, error) {
	if !caughtUp || !seen.done() || len(round.Shards) == 0 {
		return 0, fmt.Errorf("%s control failed: %s", round.Name, seen)
	}
	held := 0
	for id := range round.Shards {
		tr := traces[id]
		if tr == nil || tr.LostInBatch != 0 || tr.LostOther != 0 || tr.canceledDuring(round) {
			return 0, fmt.Errorf("%s control: missing or unexpected lease evidence for shard %d", round.Name, id)
		}
		switch round.Name {
		case "idle":
			if tr.LostAtStart == 0 {
				return 0, fmt.Errorf("idle control: shard %d did not lose its lease before reading", id)
			}
		case "short":
			if tr.LostAtStart != 0 {
				return 0, fmt.Errorf("short control: shard %d lost its lease", id)
			}
			if tr.held(round.Frozen, round.Resumed) {
				held++
			}
		default:
			return 0, fmt.Errorf("unknown control %q", round.Name)
		}
	}
	if round.Name == "short" && held == 0 {
		return 0, fmt.Errorf("short control: no changed shard waited through the pause")
	}
	return held, nil
}
