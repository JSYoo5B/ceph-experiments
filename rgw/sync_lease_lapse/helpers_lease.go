package sync_lease_lapse

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"
)

// readTraces reads what the shards of the destination have logged since the round began.
func (z *zones) readTraces(r *round, after progress) map[int]*shardTrace {
	z.lab.T.Helper()
	traces := readShardTraces(z.destinationLog(), r.Started)
	var lines []string
	for _, shard := range slices.Sorted(maps.Keys(r.Shards)) {
		trace := traces[shard]
		if trace == nil {
			trace = &shardTrace{}
		}
		lines = append(lines, fmt.Sprintf("shard %d (marker of the source %s): lease lost in a batch %d, before a read %d, otherwise %d; entries started %v; reads from %q; read held over the wait %v",
			shard, r.Shards[shard], trace.LostInBatch, trace.LostAtStart, trace.LostOther, trace.Entries, trace.Marker, trace.held(r.Waiting, r.Resumed)))
	}
	z.lab.T.Logf("round %s, after a wait of %s: %s\n%s", r.Name, r.Resumed.Sub(r.Waiting).Round(time.Millisecond), after, strings.Join(lines, "\n"))
	return traces
}

// checkIdleControl requires that all changed shards lost their leases before a read.
func checkIdleControl(r *round, traces map[int]*shardTrace) error {
	for shard := range r.Shards {
		trace := traces[shard]
		if err := checkNoLapse(r, trace); err != nil {
			return fmt.Errorf("shard %d: %w", shard, err)
		}
		if trace.LostAtStart == 0 {
			return fmt.Errorf("shard %d did not lose its lease before reading", shard)
		}
	}
	return nil
}

// checkShortControl requires that no changed shard lost its lease and that at least one of
// them waited for the source.
func checkShortControl(r *round, traces map[int]*shardTrace) error {
	held := 0
	for shard := range r.Shards {
		trace := traces[shard]
		if err := checkNoLapse(r, trace); err != nil {
			return fmt.Errorf("shard %d: %w", shard, err)
		}
		if trace.LostAtStart != 0 {
			return fmt.Errorf("shard %d lost its lease", shard)
		}
		if trace.held(r.Waiting, r.Resumed) {
			held++
		}
	}
	if held == 0 {
		return fmt.Errorf("no changed shard waited through the pause")
	}
	return nil
}

func checkNoLapse(r *round, trace *shardTrace) error {
	if trace == nil || trace.LostInBatch != 0 || trace.LostOther != 0 || trace.canceledDuring(r) {
		return fmt.Errorf("missing or unexpected lease evidence")
	}
	return nil
}

func requireLeaseLostDuringRead(t *testing.T, r *round, traces map[int]*shardTrace) {
	t.Helper()
	shards, err := lostDuringRead(r, traces)
	if err != nil {
		t.Fatalf("condition not established: %v", err)
	}
	t.Logf("the shards %v of %d changed ones found their lease lost in the batch that they had read", shards, len(r.Shards))
}

// lostDuringRead returns the changed shards that found their lease lost when their read of
// the data log got its answer. It is an error if there is none, or if the log does not tell
// it for each changed shard.
func lostDuringRead(r *round, traces map[int]*shardTrace) ([]int, error) {
	var shards []int
	for shard, marker := range r.Shards {
		trace := traces[shard]
		if trace == nil || marker == "" || trace.LostOther != 0 {
			return nil, fmt.Errorf("incomplete trace or marker for shard %d", shard)
		}
		if trace.lostDuringRead(r, marker) {
			shards = append(shards, shard)
		}
	}
	if len(shards) == 0 {
		return nil, fmt.Errorf("no changed shard lost its lease during a read")
	}
	slices.Sort(shards)
	return shards, nil
}

// lostDuringRead is about one shard, whose newest entry in the source has the marker.
func (s *shardTrace) lostDuringRead(r *round, marker string) bool {
	return s != nil && (s.LostInBatch > 0 || s.canceledDuring(r) && slices.Contains(s.Entries, marker))
}

// canceledDuring reports whether a read over the whole wait was canceled. This alone does
// not tell why, so the shard must also have processed the entry when it tried again.
func (s *shardTrace) canceledDuring(r *round) bool {
	return slices.ContainsFunc(s.Reads, func(read shardRead) bool {
		return read.Canceled && read.Start.Before(r.Waiting) && read.End.After(r.Resumed)
	})
}
