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
	if len(queue) != 1 || !queue[0].is("kept/slow") || queue[0].is("kept/after") || !queue[0].InProgress {
		t.Errorf("%+v", queue)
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
	idle, running := []task{{}}, []task{{InProgress: true}}
	for name, c := range map[string]struct {
		later                 result
		queue                 []task
		reproduced, wantError bool
	}{
		"it stayed in the queue":      {result{Listed: true}, idle, true, false},
		"it ran":                      {result{Flattened: true}, nil, false, false},
		"another task still runs":     {result{Listed: true}, running, false, true},
		"it is lost":                  {result{}, nil, false, true},
		"it ran, but is still listed": {result{Listed: true, Flattened: true}, idle, false, true},
		"it ran, but another waits":   {result{Flattened: true}, idle, false, true},
	} {
		symptoms, err := judge(c.later, c.queue)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
