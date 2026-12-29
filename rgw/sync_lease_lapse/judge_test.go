package sync_lease_lapse_test

import (
	"bytes"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// lapseOutcome is what the destination showed after the source had not answered
// for longer than the lease period.
type lapseOutcome struct {
	Round  *leaseLapseRound
	Traces map[int]*shardTrace
	// Seen is the last look at the destination, Took later than the source's
	// resume. CaughtUp says that the destination caught up within the bound of
	// the round.
	Seen     leaseLapseSeen
	Took     time.Duration
	CaughtUp bool
	// Recovery is what the destination showed after a restart of its gateway.
	// It is nil if the destination caught up without one.
	Recovery *lapseRecovery
}

type lapseRecovery struct {
	Seen     leaseLapseSeen
	Took     time.Duration
	CaughtUp bool
}

// judgeLapse returns a symptom when the destination stayed behind, every shard
// behind shows the batch that it passed on its lost lease, and a restart of the
// destination's gateway made it catch up. A shard behind without that signature
// is another fault and an error, and so is a round in which no shard lost its
// lease inside a batch.
func judgeLapse(o lapseOutcome) ([]string, error) {
	skipped, err := skippedShards(o.Round, o.Traces, o.Seen, o.CaughtUp)
	switch {
	case err != nil:
		return nil, err
	case o.CaughtUp && o.Recovery != nil:
		return nil, fmt.Errorf("the destination's gateway was restarted although the destination had caught up")
	case o.CaughtUp:
		return nil, nil
	case o.Recovery == nil:
		return nil, fmt.Errorf("the destination stayed behind and its gateway was not restarted: %s", o.Seen)
	case !o.Recovery.CaughtUp || !o.Recovery.Seen.done():
		return nil, fmt.Errorf("restart did not restore replication: %s", o.Recovery.Seen)
	}
	return []string{fmt.Sprintf("the source did not answer the destination's reads of its data log for %s; the destination's shards %v then found their sync lease lost inside the batch they read, read on from the source's newest markers without starting the entries, and left their stored markers behind; %s after the source answered again: %s. After a restart of the destination's gateway: caught up after %s: %s",
		o.Round.Resumed.Sub(o.Round.Frozen).Round(time.Millisecond), skipped, o.Took, o.Seen, o.Recovery.Took, o.Recovery.Seen)}, nil
}

// skippedShards returns the shards behind, each of which must have passed a
// batch on a lost lease. It returns none if the destination caught up.
func skippedShards(round *leaseLapseRound, traces map[int]*shardTrace, seen leaseLapseSeen, caughtUp bool) ([]int, error) {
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

// checkControl checks a control round: the destination caught up, and the
// changed shards lost their leases before a read in the idle round and not at
// all in the short one, in which at least one of them waited for the source.
func checkControl(round *leaseLapseRound, traces map[int]*shardTrace, seen leaseLapseSeen, caughtUp bool) error {
	if !caughtUp || !seen.done() || len(round.Shards) == 0 {
		return fmt.Errorf("%s control failed: %s", round.Name, seen)
	}
	held := 0
	for id := range round.Shards {
		tr := traces[id]
		if tr == nil || tr.LostInBatch != 0 || tr.LostOther != 0 || tr.canceledDuring(round) {
			return fmt.Errorf("%s control: missing or unexpected lease evidence for shard %d", round.Name, id)
		}
		switch round.Name {
		case "idle":
			if tr.LostAtStart == 0 {
				return fmt.Errorf("idle control: shard %d did not lose its lease before reading", id)
			}
		case "short":
			if tr.LostAtStart != 0 {
				return fmt.Errorf("short control: shard %d lost its lease", id)
			}
			if tr.held(round.Frozen, round.Resumed) {
				held++
			}
		default:
			return fmt.Errorf("unknown control %q", round.Name)
		}
	}
	if round.Name == "short" && held == 0 {
		return fmt.Errorf("short control: no changed shard waited through the pause")
	}
	return nil
}

// missingObject reports whether a GET answered that the object does not exist.
// Any answer but that and the exact bytes is an error.
func missingObject(status int, got, want []byte, err error) (bool, error) {
	if err != nil {
		return false, err
	}
	if status == http.StatusOK && bytes.Equal(got, want) {
		return false, nil
	}
	if status == http.StatusNotFound && harness.S3ErrorCode(got) == "NoSuchKey" {
		return true, nil
	}
	return false, fmt.Errorf("unexpected GET response (HTTP %d, %d bytes)", status, len(got))
}
