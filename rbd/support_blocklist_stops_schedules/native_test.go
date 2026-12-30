package support_blocklist_stops_schedules_test

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

const image = "mirrored/image"

// TestScheduleAfterBlocklist reports whether the scheduled mirror snapshots stop
// for good when the RADOS clients of the manager modules are blocklisted.
func TestScheduleAfterBlocklist(t *testing.T) {
	// Given an image that gets a mirror snapshot every minute.
	lab := harness.Start(t)
	lab.Exec("rbd", "create", image, "--size", "4M")
	lab.Exec("rbd", "mirror", "pool", "enable", "mirrored", "image")
	// A mirror snapshot needs a peer. Nothing connects to it.
	lab.Exec("rbd", "mirror", "pool", "peer", "add", "mirrored", "client.peer@remote")
	lab.Exec("rbd", "mirror", "image", "enable", image, "snapshot")
	lab.Exec("rbd", "mirror", "snapshot", "schedule", "add", "--pool", "mirrored", "--image", "image", "1m")
	waitSnapshots(t, lab, "before the blocklist")

	// When the addresses of these clients are on the blocklist.
	manager := readManager(t, lab)
	addresses := manager.addresses()
	if len(addresses) == 0 {
		t.Fatalf("condition not established: the manager has no clients: %+v", manager)
	}
	for _, address := range addresses {
		lab.Exec("ceph", "osd", "blocklist", "add", address, "3600")
	}
	// A snapshot that began before can still end.
	time.Sleep(10 * time.Second)
	last := requireSnapshot(t, lab)

	// Then an affected manager makes no snapshot in the next five minutes, until
	// it starts again. A fixed one connects with new clients and goes on.
	time.Sleep(5 * time.Minute)
	made := requireSnapshot(t, lab) - last
	t.Logf("the last snapshot ID grew by %d in five minutes", made)
	after := readManager(t, lab)
	symptoms, err := judge(made, manager.ID == after.ID)
	restartManager(t, lab)
	waitSnapshots(t, lab, "after the restart of the manager")
	lab.Report(symptoms, err)
}

// readManager reads the active manager and its clients.
func readManager(t *testing.T, lab *harness.Lab) manager {
	t.Helper()
	m := harness.Decode[manager](t, lab.Exec("ceph", "mgr", "dump", "--format", "json"))
	t.Logf("manager %d with the clients %v", m.ID, m.addresses())
	return m
}

// restartManager restarts the container of the only manager. After "ceph mgr fail"
// the same process could become active again.
func restartManager(t *testing.T, lab *harness.Lab) {
	t.Helper()
	managers, err := lab.Cluster.Managers(lab.Ctx)
	if err != nil || len(managers) != 1 {
		t.Fatalf("got %d managers, want 1: %v", len(managers), err)
	}
	timeout := 30 * time.Second
	if err := managers[0].Stop(lab.Ctx, &timeout); err != nil {
		t.Fatal(err)
	}
	if err := managers[0].Start(lab.Ctx); err != nil {
		t.Fatal(err)
	}
}

// lastSnapshot returns the highest ID of a mirror snapshot of the image.
func lastSnapshot(ctx context.Context, lab *harness.Lab) (int, error) {
	code, out, err := harness.ExecCombined(ctx, lab.Client, "rbd", "snap", "ls", "--all", image, "--format", "json")
	if err != nil {
		return 0, err
	}
	var snapshots []snapshot
	if err := json.Unmarshal(out, &snapshots); code != 0 || err != nil {
		return 0, fmt.Errorf("the snapshots of %s: exit status %d, %v: %s", image, code, err, out)
	}
	return lastMirror(snapshots), nil
}

func requireSnapshot(t *testing.T, lab *harness.Lab) int {
	t.Helper()
	last, err := lastSnapshot(lab.Ctx, lab)
	if err != nil {
		t.Fatal(err)
	}
	return last
}

// waitSnapshots waits until the schedule made two more snapshots.
func waitSnapshots(t *testing.T, lab *harness.Lab, when string) {
	t.Helper()
	last, seen := requireSnapshot(t, lab), 0
	polled, err := harness.Poll(lab.Ctx, 5*time.Minute, 30*time.Second, 5*time.Second, func(ctx context.Context) (int, bool, error) {
		now, err := lastSnapshot(ctx, lab)
		if err != nil {
			return seen, false, err
		}
		if now > last {
			last = now
			seen++
		}
		return seen, seen >= 2, nil
	})
	if err != nil {
		t.Fatalf("control not established: scheduled snapshots %s: %d, %v", when, seen, err)
	}
	t.Logf("%s: two more snapshots after %s", when, polled.Elapsed.Round(time.Second))
}
