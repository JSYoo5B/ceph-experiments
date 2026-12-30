package namer_prints_name_for_missing_device_test

import "fmt"

// observation has the exit status of the helper and what it printed without errors.
type observation struct {
	Exit   int
	Output string
}

// judge returns the symptom that a missing device has a name.
func judge(o observation) ([]string, error) {
	switch o {
	case observation{Output: "/@"}:
		return []string{"the helper prints only separators for a missing device and succeeds"}, nil
	case observation{Exit: 1}:
		return nil, nil
	}
	return nil, fmt.Errorf("a missing device: %+v", o)
}
