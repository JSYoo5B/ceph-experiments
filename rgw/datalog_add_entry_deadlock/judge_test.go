package datalog_add_entry_deadlock_test

import (
	"fmt"
	"net/http"
)

// A request without an answer has one of these instead of a status.
const (
	// silent is a request that the client gave up after its timeout.
	silent = 0
	// broken is any other error of the connection.
	broken = -1
)

// observation has the numbers of uploads that succeed after the pause and that have no answer
// in time, and the status of another request after them.
type observation struct {
	Succeeded, Silent int
	Other             int
}

// judge returns the symptom that the gateway does not answer any more.
func judge(o observation) ([]string, error) {
	switch o {
	case observation{Silent: many, Other: silent}:
		return []string{"the gateway has no thread left and does not answer any more"}, nil
	case observation{Succeeded: many, Other: http.StatusOK}:
		return nil, nil
	}
	return nil, fmt.Errorf("%d uploads: %+v", many, o)
}
