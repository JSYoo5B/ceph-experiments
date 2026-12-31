package pool_removal_stops_rbd_task_queue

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
	if len(queue) != 1 || queue[0].neverRan("kept/slow") || !queue[0].is("kept/slow") || queue[0].is("kept/after") || !queue[0].InProgress {
		t.Errorf("%+v", queue)
	}
}

func TestTaskNeverRan(t *testing.T) {
	for document, want := range map[string]bool{
		`{"refs":{"image_name":"after","pool_name":"kept"}}`:                                            true,
		`{"refs":{"image_name":"slow","pool_name":"kept"}}`:                                             false,
		`{"refs":{"image_name":"after","pool_name":"kept"},"retry_message":"error","retry_attempts":1}`: false,
	} {
		var e task
		if err := json.Unmarshal([]byte(document), &e); err != nil {
			t.Fatal(err)
		}
		if got := e.neverRan("kept/after"); got != want {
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
