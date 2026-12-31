package pool_removal_stops_rbd_task_queue

import (
	"testing"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

// TestTaskOfDeletedPool deletes a pool while a task of the manager for one of its images waits
// in the queue.
func TestTaskOfDeletedPool(t *testing.T) {
	// Given two pools with clones, in which the manager can flatten a clone each. Another clone
	// has 1 TiB. Nothing was written to it, but the number of its objects makes the flatten
	// slow.
	lab := harness.Start(t)
	lab.Exec("ceph", "config", "set", "mon", "mon_allow_pool_delete", "true")
	createClones(lab, "kept/small", "4M", "kept/before", "kept/after")
	createClones(lab, "deleted/small", "4M", "deleted/before", "deleted/queued")
	createClones(lab, "kept/large", "1T", "kept/slow")
	addFlatten(lab, "kept/before")
	requireDone(t, waitFlatten(lab, "kept/before"))
	addFlatten(lab, "deleted/before")
	requireDone(t, waitFlatten(lab, "deleted/before"))

	// When a pool is deleted while its task waits behind a slow one of the other pool, and a
	// new task follows after the manager has reached the one of the deleted pool.
	addFlatten(lab, "kept/slow")
	addFlatten(lab, "deleted/queued")
	requireRunning(lab, "kept/slow", "deleted/queued")
	lab.Exec("ceph", "osd", "pool", "delete", "deleted", "deleted", "--yes-i-really-really-mean-it")
	requireRunning(lab, "kept/slow", "deleted/queued")
	waitForNextTask(lab, "kept/slow")
	addFlatten(lab, "kept/after")
	got := waitFlatten(lab, "kept/after")

	// Then the manager drops the task of the deleted pool and runs the new one. The defect is
	// reproduced if both stay in the queue and the new one was never tried.
	switch q := got.Queue; {
	case !got.Flattened && len(q) == 2 && q[0].is("deleted/queued") && !q[0].InProgress && q[1].neverRan("kept/after"):
		lab.Reproduced("a task of another pool never ran after the pool was deleted")
	case got.done():
		lab.NotReproduced()
	default:
		t.Fatalf("the queue neither stopped at the task of the deleted pool nor ran the later task: %+v", got)
	}
}
