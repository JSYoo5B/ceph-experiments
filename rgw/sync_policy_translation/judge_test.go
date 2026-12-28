package sync_policy_translation_test

import (
	"fmt"
	"net/http"
)

// replica is an object at the destination with its storage class.
type replica struct {
	class            string
	missing, changed bool
}

// priorityObservation is what the destination held of the objects of both
// pipes.
type priorityObservation struct {
	// blue and red are the replicas while both pipes existed.
	blue, red replica
	// fallback is the replica of a blue object written after the removal of
	// the high pipe, afterBlue and afterRed are the earlier replicas then.
	fallback, afterBlue, afterRed replica
	// excluded are the replicas of objects that no pipe selects.
	excluded []string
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
