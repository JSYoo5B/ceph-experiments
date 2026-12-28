package sync_policy_translation_test

import (
	"net/http"
	"testing"
)

func TestJudgePriority(t *testing.T) {
	ia := replica{class: "STANDARD_IA"}
	standard := replica{class: "STANDARD"}
	missing := replica{missing: true}
	for _, tc := range []struct {
		name    string
		change  func(*priorityObservation)
		count   int
		invalid bool
	}{
		{"both selected", func(o *priorityObservation) {}, 0, false},
		{"low pipe alone wins", func(o *priorityObservation) {
			o.blue, o.afterBlue = standard, standard
			o.red, o.afterRed = missing, missing
		}, 3, false},
		{"red absent", func(o *priorityObservation) { o.red, o.afterRed = missing, missing }, 1, false},
		{"wrong red class", func(o *priorityObservation) { o.red = standard }, 1, false},
		{"excluded", func(o *priorityObservation) { o.excluded = []string{"/published/green"} }, 1, false},
		{"fallback missing", func(o *priorityObservation) { o.fallback = missing }, 1, false},
		{"fallback wrong class", func(o *priorityObservation) { o.fallback = ia }, 1, false},
		{"blue disappears", func(o *priorityObservation) { o.afterBlue = missing }, 1, false},
		{"red changes", func(o *priorityObservation) { o.afterRed.changed = true }, 1, false},
		{"no positive control", func(o *priorityObservation) { o.blue = missing }, 0, true},
		{"no listing", func(o *priorityObservation) { o.red = replica{} }, 0, true},
		{"inconsistent absence", func(o *priorityObservation) { o.red.missing = true }, 0, true},
		{"wrong initial bytes", func(o *priorityObservation) { o.blue.changed = true }, 0, true},
		{"missing final evidence", func(o *priorityObservation) { o.afterBlue = replica{} }, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := priorityObservation{blue: ia, red: ia, fallback: standard, afterBlue: ia, afterRed: ia}
			tc.change(&o)
			symptoms, err := judgePriority(o)
			if (err != nil) != tc.invalid || len(symptoms) != tc.count {
				t.Fatalf("symptoms %v, error %v; want %d symptoms, invalid %t", symptoms, err, tc.count, tc.invalid)
			}
		})
	}
}

func TestJudgeUserMode(t *testing.T) {
	for _, tc := range []struct {
		name    string
		change  func(*userModeObservation)
		count   int
		invalid bool
	}{
		{"denied until the grant", func(o *userModeObservation) {}, 0, false},
		{"replicated before the grant", func(o *userModeObservation) { o.beforeGrant = true }, 1, false},
		{"source allows the read", func(o *userModeObservation) { o.directRead = http.StatusOK; o.beforeGrant = true }, 0, true},
		{"object missing at the source", func(o *userModeObservation) { o.directRead = http.StatusNotFound }, 0, true},
		{"nothing replicates", func(o *userModeObservation) { o.readable, o.afterGrant = false, false }, 0, true},
		{"grant has no effect", func(o *userModeObservation) { o.afterGrant = false }, 0, true},
		{"replica lost after the grant", func(o *userModeObservation) { o.beforeGrant, o.afterGrant = true, false }, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := userModeObservation{directRead: http.StatusForbidden, readable: true, afterGrant: true}
			tc.change(&o)
			symptoms, err := judgeUserMode(o)
			if (err != nil) != tc.invalid || len(symptoms) != tc.count {
				t.Fatalf("symptoms %v, error %v; want %d symptoms, invalid %t", symptoms, err, tc.count, tc.invalid)
			}
		})
	}
}
