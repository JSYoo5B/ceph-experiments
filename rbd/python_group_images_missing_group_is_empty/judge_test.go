package python_group_images_missing_group_is_empty_test

import "fmt"

// observation has the answer of the Python binding and the exit status of rbd.
type observation struct {
	Python string
	Exit   int
}

// empty is the answer for a group without images.
var empty = observation{Python: "0 images"}

// judge returns the symptom that a missing group looks like an empty one in Python. rbd
// must succeed in both cases, because it hides the error for a missing group itself.
func judge(o observation) ([]string, error) {
	switch o {
	case empty:
		return []string{"a missing group has an empty list of images"}, nil
	case observation{Python: "missing"}:
		return nil, nil
	}
	return nil, fmt.Errorf("a missing group: %+v", o)
}
