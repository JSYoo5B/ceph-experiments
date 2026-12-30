package policy_string_not_equals_multiple_values_test

import (
	"fmt"
	"net/http"
)

// answer is the status of a request and, unless it is 200, the error code.
type answer struct {
	Status int
	Error  string
}

var (
	allowed = answer{Status: http.StatusOK}
	denied  = answer{http.StatusForbidden, "AccessDenied"}
)

// answers has the answers to a listing with an excluded prefix and with another one.
type answers struct {
	Excluded, Other answer
}

// observation has the answers of the buckets that exclude one and two prefixes.
type observation struct {
	One, Two answers
}

// judge returns the symptom that the policy allows an excluded prefix if its list
// has two values.
func judge(o observation) ([]string, error) {
	correct := answers{Excluded: denied, Other: allowed}
	switch {
	case o.One != correct:
		return nil, fmt.Errorf("control not established: with one value: %+v", o.One)
	case o.Two == answers{Excluded: allowed, Other: allowed}:
		return []string{"StringNotEquals with two values matches a listed value"}, nil
	case o.Two != correct:
		return nil, fmt.Errorf("with two values: %+v", o.Two)
	}
	return nil, nil
}
