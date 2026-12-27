package rgw_sync_policy_translation_test

import (
	"fmt"
	"net/http"
	"testing"
)

type replica struct {
	class            string
	missing, changed bool
}

type priorityObservation struct {
	blue, red, fallback, afterBlue, afterRed replica
	excluded                                 []string
}

// judgePriority returns the symptoms of the priority defect, or an error when
// an observation cannot support a result.
func judgePriority(o priorityObservation) ([]string, error) {
	var symptoms []string
	for _, sample := range []struct {
		name string
		r    replica
		want string
	}{
		{"blue", o.blue, "STANDARD_IA"}, {"red", o.red, "STANDARD_IA"},
		{"fallback", o.fallback, "STANDARD"}, {"blue after removal", o.afterBlue, "STANDARD_IA"}, {"red after removal", o.afterRed, "STANDARD_IA"},
	} {
		r := sample.r
		if r.missing {
			if r.class != "" || r.changed || sample.name == "blue" {
				return nil, fmt.Errorf("invalid or missing control: %s", sample.name)
			}
			if sample.name != "red after removal" || !o.red.missing {
				symptoms = append(symptoms, sample.name+" missing")
			}
			continue
		}
		if r.class != "STANDARD" && r.class != "STANDARD_IA" {
			return nil, fmt.Errorf("unknown class for %s", sample.name)
		}
		if r.changed {
			if sample.name == "blue" || sample.name == "red" || sample.name == "fallback" {
				return nil, fmt.Errorf("wrong initial bytes for %s", sample.name)
			}
			symptoms = append(symptoms, sample.name+" changed bytes")
		}
		if r.class != sample.want {
			symptoms = append(symptoms, fmt.Sprintf("%s has %s, want %s", sample.name, r.class, sample.want))
		}
	}
	for _, path := range o.excluded {
		symptoms = append(symptoms, "unexpected replica "+path)
	}
	return symptoms, nil
}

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

// userModeObservation is what the pipe's user could read at the source and
// what the destination held.
type userModeObservation struct {
	// directRead is the status of the user's own read of the denied object.
	directRead int
	// readable is the replica of the object that the user may read.
	readable bool
	// beforeGrant and afterGrant are the replica of the denied object before
	// and after the source granted the user its data.
	beforeGrant, afterGrant bool
}

// judgeUserMode returns the symptoms of the authorization defect, or an error
// when an observation cannot support a result.
func judgeUserMode(o userModeObservation) ([]string, error) {
	switch {
	case o.directRead != http.StatusForbidden:
		return nil, fmt.Errorf("the source answered the user's own read with status %d, want 403", o.directRead)
	case !o.readable:
		return nil, fmt.Errorf("the pipe did not replicate the object its user may read")
	case !o.afterGrant:
		return nil, fmt.Errorf("the denied object is absent after the grant")
	case o.beforeGrant:
		return []string{"an object that the source denies the pipe's user replicated"}, nil
	}
	return nil, nil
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
