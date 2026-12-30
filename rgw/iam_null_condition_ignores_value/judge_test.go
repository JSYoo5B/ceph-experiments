package iam_null_condition_ignores_value_test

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

// answers has the answers to an upload with the header and to one without it.
type answers struct {
	With, Without answer
}

// observation has the answers of the buckets whose policies deny an upload if Null
// is "true" and if it is "false".
type observation struct {
	True, False answers
}

// judge returns the symptom that a condition with the value "false" is evaluated
// like one with "true".
func judge(o observation) ([]string, error) {
	whenAbsent, whenPresent := answers{With: allowed, Without: denied}, answers{With: denied, Without: allowed}
	switch {
	case o.True != whenAbsent:
		return nil, fmt.Errorf("control not established: with the value true: %+v", o.True)
	case o.False == whenAbsent:
		return []string{"a Null condition with the value false has the effect of true"}, nil
	case o.False != whenPresent:
		return nil, fmt.Errorf("with the value false: %+v", o.False)
	}
	return nil, nil
}
