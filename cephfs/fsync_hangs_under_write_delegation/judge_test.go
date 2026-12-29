package fsync_hangs_under_write_delegation_test

import "fmt"

// answer is what fsync returned, if it did in 30 seconds.
type answer struct {
	Answered bool `json:"answered"`
	Result   int  `json:"result"`
}

var succeeded = answer{Answered: true}

// judge returns the symptom that fsync did not return under the delegation.
// control is the fsync without one, which must have succeeded.
func judge(control, delegated answer) ([]string, error) {
	switch {
	case control != succeeded:
		return nil, fmt.Errorf("control not established: fsync without a delegation: %+v", control)
	case !delegated.Answered:
		return []string{"fsync does not return under a write delegation"}, nil
	case delegated != succeeded:
		return nil, fmt.Errorf("fsync failed under the delegation: %+v", delegated)
	}
	return nil, nil
}
