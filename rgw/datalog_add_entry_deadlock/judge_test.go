package datalog_add_entry_deadlock_test

import "fmt"

// observation is the number of uploads that succeed after the pause, and whether the gateway
// answers another request.
type observation struct {
	Succeeded int
	Serves    bool
}

// judge returns the symptom that the gateway does not answer any more.
func judge(o observation) ([]string, error) {
	switch o {
	case observation{}:
		return []string{"the gateway has no thread left and does not answer any more"}, nil
	case observation{many, true}:
		return nil, nil
	}
	return nil, fmt.Errorf("%d uploads: %+v", many, o)
}
