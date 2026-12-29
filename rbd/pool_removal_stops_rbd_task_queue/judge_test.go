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
}

func (t task) is(image string) bool { return t.Refs.Pool+"/"+t.Refs.Image == image }

// result is what became of the flatten of a clone.
type result struct {
	// Listed reports whether the queue still has the task.
	Listed bool
	// Flattened reports whether the clone has no parent.
	Flattened bool
}

// hasParent reports whether info, the output of "rbd info", names a parent.
func hasParent(info string) bool { return strings.Contains(info, "\n\tparent: ") }

// judge returns the symptom that the later task stayed in the queue. queue is
// what the queue has at the end. Without the symptom the later task must be done
// and the queue empty.
func judge(later result, queue []task) ([]string, error) {
	switch {
	case later == result{Listed: true}:
		for _, t := range queue {
			if t.InProgress {
				return nil, fmt.Errorf("the manager still runs a task: %+v", queue)
			}
		}
		return []string{"a task of another pool never ran after the pool was deleted"}, nil
	case later != result{Flattened: true} || len(queue) > 0:
		return nil, fmt.Errorf("the later task neither stayed in the queue nor ran: %+v, queue %+v", later, queue)
	}
	return nil, nil
}
