package ec_async_recovery_below_min_size

import (
	"fmt"
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestAsyncRecoveryMinSize writes to an EC pool with just enough shards, of which one
// has missed earlier writes.
func TestAsyncRecoveryMinSize(t *testing.T) {
	// Given an EC pool that needs three of its four shards, and one shard that is down
	// and has missed 20 objects. One missed object is enough for an asynchronous
	// recovery, and norecover keeps the shard behind.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "osd", "osd_async_recovery_min_cost", "0")
	lab.Exec("ceph", "osd", "set", "noout")
	createPool(lab, "k=2", "m=2", minSize)
	requireWrite(lab, "all-up", 1)
	group := waitClean(lab, 4)
	lab.Exec("ceph", "osd", "set", "norecover")
	behind, other := findOSD(lab, group.Up[3]), findOSD(lab, group.Up[2])
	stopOSD(lab, behind)
	requireWrite(lab, "one-down", 20)

	// When another shard stops, and only then the one that is behind comes back.
	stopOSD(lab, other)
	requireShardsUp(t, readGroup(lab), 2)
	startOSD(lab, behind)
	answered := write(lab, "three-up", 1)
	group = readGroup(lab)

	// Then three shards are up, which is enough for a write. The defect is reproduced if
	// the primary leaves out the one that is behind and blocks the write.
	requireShardsUp(t, group, minSize)
	requireBehind(t, group)
	switch {
	case !answered && group.has("peered") && group.acting() < minSize:
		lab.Reproduced(fmt.Sprintf("%d shards are up, but only %d are acting, and a write got no answer", group.up(), group.acting()))
	case answered && group.has("active") && group.acting() >= minSize:
		lab.NotReproduced()
	default:
		t.Fatalf("the write has the answer %t, but the placement group is: %+v", answered, group)
	}
}
