package python_group_snaps_missing_group_crashes_test

import "fmt"

const (
	aborted  = 128 + 6
	segfault = 128 + 11
)

// observation has the exit status of the program and how often it got an empty list or the
// exception for a missing group.
type observation struct {
	Exit, Empty, Missing int
}

// judge returns the symptom that the program dies.
func judge(o observation) ([]string, error) {
	switch o {
	case observation{Exit: aborted}:
		return []string{"the program aborts"}, nil
	case observation{Exit: segfault}:
		return []string{"the program ends with a segmentation fault"}, nil
	case observation{Missing: rounds}:
		return nil, nil
	}
	return nil, fmt.Errorf("a missing group: %+v", o)
}
