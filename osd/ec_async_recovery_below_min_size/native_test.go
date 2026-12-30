package ec_async_recovery_below_min_size_test

import (
	"context"
	_ "embed"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
	"github.com/JSYoo5B/ceph-testcontainers-go/ceph"
)

const pool = "tc-ec"

//go:embed write.py
var writeProgram string

// TestAsyncRecoveryMinSize reports whether a placement group of an EC pool blocks
// writes, because it recovers a shard asynchronously that it needs for min_size.
func TestAsyncRecoveryMinSize(t *testing.T) {
	// Given an EC pool with two data and two coding shards and min_size 3. One
	// shard is down while objects are written, and recovery is off.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "osd", "osd_async_recovery_min_cost", "0")
	lab.Exec("ceph", "osd", "set", "noout")
	lab.Exec("ceph", "osd", "erasure-code-profile", "set", "tc-k2m2", "k=2", "m=2", "crush-failure-domain=osd")
	lab.Exec("ceph", "osd", "pool", "create", pool, "1", "1", "erasure", "tc-k2m2")
	lab.Exec("ceph", "osd", "pool", "set", pool, "min_size", "3")
	requireWrite(t, lab, "all-up", 1)
	group := readGroup(t, lab)
	// The manager can report an older state for a few seconds.
	for deadline := time.Now().Add(time.Minute); group.State != "active+clean" && time.Now().Before(deadline); group = readGroup(t, lab) {
		time.Sleep(time.Second)
	}
	if group.State != "active+clean" || group.up() != 4 {
		t.Fatalf("condition not established: the placement group: %+v", group)
	}
	lab.Exec("ceph", "osd", "set", "norecover")
	behind, last := findOSD(t, lab, group.Up[3]), findOSD(t, lab, group.Up[2])
	stop(t, lab, behind)
	requireWrite(t, lab, "one-down", 20)

	// When another OSD stops and the first one comes back, so that three of the
	// four shards are up and one of them misses these objects.
	stop(t, lab, last)
	if group = readGroup(t, lab); group.up() != 2 {
		t.Fatalf("condition not established: two OSDs are down: %+v", group)
	}
	start(t, lab, behind)
	answered := write(t, lab, "three-up", 1)
	group = readGroup(t, lab)

	// Then an affected primary leaves the shard that is behind out of the acting
	// set, which has only two shards and blocks the write. A fixed one keeps it,
	// because min_size needs it.
	lab.Report(judge(answered, group))
}

// write writes count objects and reports whether all got an answer.
func write(t *testing.T, lab *harness.Lab, prefix string, count int) bool {
	t.Helper()
	answered := harness.Decode[bool](t, lab.Python(writeProgram, pool, prefix, fmt.Sprint(count)))
	t.Logf("%d writes %s: answered %t", count, prefix, answered)
	return answered
}

func requireWrite(t *testing.T, lab *harness.Lab, prefix string, count int) {
	t.Helper()
	if !write(t, lab, prefix, count) {
		t.Fatalf("control not established: writes %s got no answer: %+v", prefix, readGroup(t, lab))
	}
}

// readGroup reads the only placement group of the pool.
func readGroup(t *testing.T, lab *harness.Lab) placementGroup {
	t.Helper()
	groups := harness.Decode[struct {
		Stats []placementGroup `json:"pg_stats"`
	}](t, lab.Exec("ceph", "pg", "ls-by-pool", pool, "--format", "json")).Stats
	if len(groups) != 1 {
		t.Fatalf("the pool has %d placement groups, want 1", len(groups))
	}
	t.Logf("%+v", groups[0])
	return groups[0]
}

func findOSD(t *testing.T, lab *harness.Lab, id int) *ceph.OSDContainer {
	t.Helper()
	osds, err := lab.Cluster.OSDs(lab.Ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, osd := range osds {
		if osd.ID == id {
			return osd
		}
	}
	t.Fatalf("no container has osd.%d", id)
	return nil
}

func stop(t *testing.T, lab *harness.Lab, osd *ceph.OSDContainer) {
	t.Helper()
	timeout := 30 * time.Second
	if err := osd.Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	waitUp(t, lab, osd.ID, false)
}

func start(t *testing.T, lab *harness.Lab, osd *ceph.OSDContainer) {
	t.Helper()
	if err := osd.Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
	waitUp(t, lab, osd.ID, true)
}

// waitUp waits until the monitors report the OSD as up or down and the placement
// group has finished peering.
func waitUp(t *testing.T, lab *harness.Lab, id int, up bool) {
	t.Helper()
	_, err := harness.Poll(lab.Ctx, 2*time.Minute, 30*time.Second, time.Second, func(context.Context) (bool, bool, error) {
		osds := harness.Decode[struct {
			OSDs []struct {
				ID int `json:"osd"`
				Up int `json:"up"`
			} `json:"osds"`
		}](t, lab.Exec("ceph", "osd", "dump", "--format", "json")).OSDs
		for _, osd := range osds {
			if osd.ID == id {
				return up, (osd.Up == 1) == up, nil
			}
		}
		return false, false, fmt.Errorf("the map has no osd.%d", id)
	})
	if err != nil {
		t.Fatalf("condition not established: osd.%d up %t: %v", id, up, err)
	}
	// The primary reports its new state to the manager every few seconds.
	time.Sleep(10 * time.Second)
	if state := readGroup(t, lab).State; strings.Contains(state, "peering") {
		t.Fatalf("condition not established: the placement group is still %s", state)
	}
}
