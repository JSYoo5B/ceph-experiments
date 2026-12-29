package pool_removal_stops_rbd_task_queue_test

import (
	"context"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestTaskOfDeletedPool reports whether a queued RBD task whose pool is deleted
// stops the later tasks of other pools.
func TestTaskOfDeletedPool(t *testing.T) {
	// Given two pools with clones, in which the manager flattens a clone each.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mon", "mon_allow_pool_delete", "true")
	createClones(lab, "kept/small", "4M", "kept/before", "kept/after")
	createClones(lab, "deleted/small", "4M", "deleted/before", "deleted/queued")
	// Nothing was written to this image. The number of its objects alone makes
	// the flatten slow.
	createClones(lab, "kept/large", "1T", "kept/slow")
	for _, clone := range []string{"kept/before", "deleted/before"} {
		addFlatten(lab, clone)
		if r := waitFlatten(t, lab, clone); r != (result{Flattened: true}) {
			t.Fatalf("control not established: the flatten of %s: %+v", clone, r)
		}
	}

	// When a pool is deleted while its task waits for a slow one of the other
	// pool.
	addFlatten(lab, "kept/slow")
	addFlatten(lab, "deleted/queued")
	requireRunning(t, lab, "before the deletion")
	lab.Exec("ceph", "osd", "pool", "delete", "deleted", "deleted", "--yes-i-really-really-mean-it")
	requireRunning(t, lab, "after the deletion")
	waitSlow(t, lab)

	// Then the task thread of an affected manager ends on the task of the deleted
	// pool, so that a new task never runs. A fixed one drops the task and runs
	// the new one.
	addFlatten(lab, "kept/after")
	lab.Report(judge(waitFlatten(t, lab, "kept/after"), tasks(t, lab)))
}

// createClones creates an image with a protected snapshot and clones of it.
func createClones(lab *harness.Lab, parent, size string, clones ...string) {
	lab.T.Helper()
	lab.Exec("rbd", "create", parent, "--size", size, "--image-feature", "layering")
	lab.Exec("rbd", "snap", "create", "--no-progress", parent+"@snap")
	lab.Exec("rbd", "snap", "protect", parent+"@snap")
	for _, clone := range clones {
		lab.Exec("rbd", "clone", parent+"@snap", clone, "--image-feature", "layering")
	}
}

func addFlatten(lab *harness.Lab, clone string) {
	lab.T.Helper()
	lab.Exec("ceph", "rbd", "task", "add", "flatten", clone)
}

// tasks returns the queue of the manager.
func tasks(t *testing.T, lab *harness.Lab) []task {
	t.Helper()
	return harness.Decode[[]task](t, lab.Exec("ceph", "rbd", "task", "list"))
}

// requireRunning requires that the slow task runs and that the task of the
// deleted pool waits behind it.
func requireRunning(t *testing.T, lab *harness.Lab, when string) {
	t.Helper()
	queue := tasks(t, lab)
	t.Logf("%s: %+v", when, queue)
	if len(queue) != 2 || !queue[0].is("kept/slow") || !queue[0].InProgress || !queue[1].is("deleted/queued") || queue[1].InProgress {
		t.Fatalf("condition not established: %s the slow task is not running with the other one behind it", when)
	}
}

// waitSlow waits until the slow task is done, and then as long as the manager
// takes to look at the next one.
func waitSlow(t *testing.T, lab *harness.Lab) {
	t.Helper()
	polled, err := harness.Poll(lab.Ctx, 6*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "rbd", "info", "kept/slow")
		return string(out), code == 0 && !hasParent(string(out)), err
	})
	if err != nil {
		t.Fatalf("condition not established: the slow task did not end: %v", err)
	}
	t.Logf("the slow task ended %s after the deletion", polled.Elapsed.Round(time.Second))
	time.Sleep(15 * time.Second)
}

// waitFlatten waits at most a minute until the task of the clone is done.
func waitFlatten(t *testing.T, lab *harness.Lab, clone string) result {
	t.Helper()
	var r result
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		r = result{Flattened: !hasParent(lab.Exec("rbd", "info", clone))}
		for _, queued := range tasks(t, lab) {
			r.Listed = r.Listed || queued.is(clone)
		}
		if r.Flattened && !r.Listed {
			break
		}
	}
	t.Logf("%s: %+v", clone, r)
	return r
}
