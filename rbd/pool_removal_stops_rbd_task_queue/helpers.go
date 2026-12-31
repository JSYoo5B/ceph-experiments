package pool_removal_stops_rbd_task_queue

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/JSYoo5B/ceph-experiments/internal/harness"
)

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

// task is an entry of the queue of the manager.
type task struct {
	Refs struct {
		Pool  string `json:"pool_name"`
		Image string `json:"image_name"`
	} `json:"refs"`
	InProgress bool `json:"in_progress"`
	// Attempts is how often the manager has executed the task without success.
	Attempts int `json:"retry_attempts"`
	// Message is the error of the last attempt.
	Message string `json:"retry_message"`
}

func (t task) is(image string) bool { return t.Refs.Pool+"/"+t.Refs.Image == image }

// neverRan tells whether the task is that of the image and was never executed.
func (t task) neverRan(image string) bool {
	return t.is(image) && !t.InProgress && t.Attempts == 0 && t.Message == ""
}

// listTasks returns the queue of the manager.
func listTasks(lab *harness.Lab) []task {
	lab.T.Helper()
	return harness.Decode[[]task](lab.T, lab.Exec("ceph", "rbd", "task", "list"))
}

// state is the queue of the manager and, read after it, whether a clone has no
// parent.
type state struct {
	Queue     []task
	Flattened bool
}

// done tells whether the flatten of the clone is done and no other task is left.
func (s state) done() bool { return s.Flattened && len(s.Queue) == 0 }

// waitFlatten waits at most a minute until the flatten of the clone is done, and
// returns the last state.
func waitFlatten(lab *harness.Lab, clone string) state {
	lab.T.Helper()
	var s state
	for deadline := time.Now().Add(time.Minute); time.Now().Before(deadline); time.Sleep(time.Second) {
		// A task that is no longer in the queue has already changed the clone.
		s = state{Queue: listTasks(lab)}
		s.Flattened = !hasParent(lab.Exec("rbd", "info", clone))
		if s.done() {
			break
		}
	}
	lab.T.Logf("%s: %+v", clone, s)
	return s
}

// hasParent tells whether info, the output of "rbd info", names a parent.
func hasParent(info string) bool { return strings.Contains(info, "\n\tparent: ") }

func requireDone(t *testing.T, s state) {
	t.Helper()
	if !s.done() {
		t.Fatalf("control not established: a flatten is not done: %+v", s)
	}
}

// requireRunning requires that one task runs and that the other one waits behind it.
func requireRunning(lab *harness.Lab, running, waiting string) {
	lab.T.Helper()
	q := listTasks(lab)
	lab.T.Logf("queue: %+v", q)
	if len(q) != 2 || !q[0].is(running) || !q[0].InProgress || !q[1].is(waiting) || q[1].InProgress {
		lab.T.Fatalf("condition not established: the task of %s is not running with the one of %s behind it: %+v", running, waiting, q)
	}
}

// waitForNextTask waits until the flatten of the clone is done, and then 15 seconds, in which
// the manager looks at the next task.
func waitForNextTask(lab *harness.Lab, clone string) {
	lab.T.Helper()
	polled, err := harness.Poll(lab.Ctx, 6*time.Minute, 30*time.Second, 2*time.Second, func(ctx context.Context) (string, bool, error) {
		code, out, err := harness.ExecCombined(ctx, lab.Client, "rbd", "info", clone)
		return string(out), code == 0 && !hasParent(string(out)), err
	})
	if err != nil {
		lab.T.Fatalf("condition not established: the flatten of %s did not end: %v", clone, err)
	}
	lab.T.Logf("the flatten of %s ended after another %s", clone, polled.Elapsed.Round(time.Second))
	time.Sleep(15 * time.Second)
}
