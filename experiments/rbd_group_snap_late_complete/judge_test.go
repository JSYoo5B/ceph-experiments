package rbd_group_snap_late_complete_test

import (
	"maps"
	"testing"
)

func TestJudge(t *testing.T) {
	removed := map[string]string{"snapshot_h": "complete", "snap_order_h": "first"}
	orphan := maps.Clone(removed)
	orphan["snapshot_v"] = "original"
	for _, tc := range []struct {
		name         string
		update, exit int
		after        map[string]string
		listed       []string
		reproduced   bool
	}{
		{"listed", 0, 0, orphan, []string{"healthy", "victim"}, true},
		{"unsorted", 0, 0, orphan, []string{"victim", "healthy"}, true},
		{"listing refused", 0, 22, orphan, nil, true},
		{"update refused", -22, 0, removed, []string{"healthy"}, false},
		{"ignored", 0, 0, removed, []string{"healthy"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := observation{Return: &tc.update, Exit: &tc.exit, Removed: removed, After: tc.after,
				HealthyID: "h", VictimID: "v", Payload: "original", Listed: tc.listed,
				Members: []string{"healthy"}, ControlMembers: []string{"healthy"}}
			symptoms, err := judge(o)
			if err != nil || (len(symptoms) > 0) != tc.reproduced {
				t.Fatalf("symptoms=%v error=%v", symptoms, err)
			}
		})
	}
}

func TestJudgeRejectsInconsistentEvidence(t *testing.T) {
	for name, change := range map[string]func(*observation){
		"missing return":          func(o *observation) { o.Return = nil },
		"missing exit":            func(o *observation) { o.Exit = nil },
		"missing payload":         func(o *observation) { o.Payload = "" },
		"missing baseline":        func(o *observation) { o.Removed = nil },
		"missing header":          func(o *observation) { o.After = nil },
		"incomplete removal":      func(o *observation) { o.Removed["snapshot_v"] = "original" },
		"leftover order":          func(o *observation) { o.Removed["snap_order_v"] = "second" },
		"lost healthy order":      func(o *observation) { delete(o.After, "snap_order_h") },
		"changed record":          func(o *observation) { o.After["snapshot_v"] = "other" },
		"restored order":          func(o *observation) { o.After["snap_order_v"] = "second" },
		"unexpected update error": func(o *observation) { *o.Return = -17 },
		"refused but changed":     func(o *observation) { *o.Return = -22 },
		"listing failed":          func(o *observation) { *o.Exit = 5; o.Listed = nil },
		"missing listing":         func(o *observation) { o.Listed = nil },
		"duplicate name":          func(o *observation) { o.Listed = []string{"healthy", "healthy"} },
		"hidden orphan":           func(o *observation) { o.Listed = []string{"healthy"} },
		"listed without record":   func(o *observation) { delete(o.After, "snapshot_v") },
		"member restored":         func(o *observation) { o.Members = o.Listed },
		"control member missing":  func(o *observation) { o.ControlMembers = nil },
	} {
		t.Run(name, func(t *testing.T) {
			o := observation{Return: new(int), Exit: new(int), HealthyID: "h", VictimID: "v", Payload: "original",
				Removed: map[string]string{"snapshot_h": "complete", "snap_order_h": "first"},
				Listed:  []string{"healthy", "victim"}, Members: []string{"healthy"}, ControlMembers: []string{"healthy"}}
			o.After = maps.Clone(o.Removed)
			o.After["snapshot_v"] = o.Payload
			change(&o)
			if _, err := judge(o); err == nil {
				t.Fatal("accepted inconsistent evidence")
			}
		})
	}
}
