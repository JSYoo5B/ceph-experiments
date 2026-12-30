package pool_removal_stops_rbd_task_queue_test

import (
	"encoding/json"
	"testing"
)

func TestTask(t *testing.T) {
	var queue []task
	document := `[{"id":"a","message":"Flattening image kept/slow","refs":{"action":"flatten","image_name":"slow","pool_name":"kept","pool_namespace":""},"sequence":1,"in_progress":true,"progress":0.1}]`
	if err := json.Unmarshal([]byte(document), &queue); err != nil {
		t.Fatal(err)
	}
	if len(queue) != 1 || queue[0].waits("kept/slow") || !queue[0].is("kept/slow") || queue[0].is("kept/after") || !queue[0].InProgress {
		t.Errorf("%+v", queue)
	}
}

func TestTaskWaits(t *testing.T) {
	for document, want := range map[string]bool{
		`{"refs":{"image_name":"after","pool_name":"kept"}}`:                                            true,
		`{"refs":{"image_name":"slow","pool_name":"kept"}}`:                                             false,
		`{"refs":{"image_name":"after","pool_name":"kept"},"retry_message":"error","retry_attempts":1}`: false,
	} {
		var e task
		if err := json.Unmarshal([]byte(document), &e); err != nil {
			t.Fatal(err)
		}
		if got := e.waits("kept/after"); got != want {
			t.Errorf("%s: %t", document, got)
		}
	}
}

func TestHasParent(t *testing.T) {
	for info, want := range map[string]bool{
		"rbd image 'a':\n\tsize 4 MiB\n\tparent: kept/small@snap\n\toverlap: 4 MiB\n": true,
		"rbd image 'a':\n\tsize 4 MiB\n":                                              false,
	} {
		if got := hasParent(info); got != want {
			t.Errorf("%q: %t", info, got)
		}
	}
}

func TestJudge(t *testing.T) {
	entry := func(pool, image string) task {
		var e task
		e.Refs.Pool, e.Refs.Image = pool, image
		return e
	}
	deleted, after := entry("deleted", "queued"), entry("kept", "after")
	running, retried, failed, deletedRuns := after, after, after, deleted
	running.InProgress = true
	retried.Attempts = 1
	failed.Message = "error"
	deletedRuns.InProgress = true
	for name, c := range map[string]struct {
		state                 state
		reproduced, wantError bool
	}{
		"the queue stopped":                 {state{Queue: []task{deleted, after}}, true, false},
		"the later task ran":                {state{Flattened: true}, false, false},
		"the later task runs":               {state{Queue: []task{deleted, running}}, false, true},
		"the later task is retried":         {state{Queue: []task{deleted, retried}}, false, true},
		"the later task has an error":       {state{Queue: []task{deleted, failed}}, false, true},
		"the task of the deleted pool runs": {state{Queue: []task{deletedRuns, after}}, false, true},
		"the task of the deleted pool left": {state{Queue: []task{after}}, false, true},
		"only the later task left":          {state{Queue: []task{deleted}}, false, true},
		"a third task waits":                {state{Queue: []task{deleted, after, entry("kept", "slow")}}, false, true},
		"the later task is lost":            {state{}, false, true},
		"the later task ran, but both wait": {state{Queue: []task{deleted, after}, Flattened: true}, false, true},
		"the later task ran, but one waits": {state{Queue: []task{deleted}, Flattened: true}, false, true},
	} {
		symptoms, err := judge(c.state)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
