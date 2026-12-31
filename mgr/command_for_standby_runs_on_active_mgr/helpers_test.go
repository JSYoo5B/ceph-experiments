package command_for_standby_runs_on_active_mgr

import (
	"encoding/json"
	"testing"
)

func TestFrom(t *testing.T) {
	r := reply{Answered: true, Daemon: "mgr.a"}
	if !r.from("a") || r.from("b") {
		t.Errorf("%+v is not only from mgr.a", r)
	}
	if (reply{Code: 110, Daemon: "mgr.a"}).from("a") {
		t.Error("a command without an answer counts as answered")
	}
}

func TestReady(t *testing.T) {
	for raw, want := range map[string]bool{
		`{"active_name":"a","standbys":[{"name":"tc-standby"}]}`: true,
		`{"active_name":"a","standbys":[]}`:                      false,
		`{"active_name":"","standbys":[{"name":"tc-standby"}]}`:  false,
		`{"active_name":"tc-standby","standbys":[{"name":"a"}]}`: false,
	} {
		var m managers
		if err := json.Unmarshal([]byte(raw), &m); err != nil {
			t.Fatal(err)
		}
		if got := m.ready(); got != want {
			t.Errorf("%s: got %t", raw, got)
		}
	}
}
