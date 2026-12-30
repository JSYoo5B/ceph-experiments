package pool_removal_stops_rbd_task_queue_test

import (
	"fmt"
	"strings"
)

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

// waits reports whether the task is that of the image and was never executed.
func (t task) waits(image string) bool {
	return t.is(image) && !t.InProgress && t.Attempts == 0 && t.Message == ""
}

// state is the queue of the manager and, read after it, whether a clone has no
// parent.
type state struct {
	Queue     []task
	Flattened bool
}

// done reports whether the flatten of the clone is done and no other task is left.
func (s state) done() bool { return s.Flattened && len(s.Queue) == 0 }

// hasParent reports whether info, the output of "rbd info", names a parent.
func hasParent(info string) bool { return strings.Contains(info, "\n\tparent: ") }

// judge returns the symptom that the queue has stopped: it still has the task of
// the deleted pool and behind it the later task, which was never executed.
// Without the symptom the later task must be done and the queue empty.
func judge(s state) ([]string, error) {
	q := s.Queue
	switch {
	case !s.Flattened && len(q) == 2 && q[0].is("deleted/queued") && !q[0].InProgress && q[1].waits("kept/after"):
		return []string{"a task of another pool never ran after the pool was deleted"}, nil
	case s.done():
		return nil, nil
	}
	return nil, fmt.Errorf("the queue neither stopped at the task of the deleted pool nor ran the later task: %+v", s)
}
