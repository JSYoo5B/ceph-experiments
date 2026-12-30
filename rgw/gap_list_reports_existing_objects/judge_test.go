package gap_list_reports_existing_objects_test

import "fmt"

const underscore, large, small = "_underscore", "large", "small"

// report has the objects that the tool reports as lost.
type report struct {
	Underscore, Large, Small bool
}

// observation has the reports before and after the loss of a part of the large object.
type observation struct {
	Before, After report
}

// judge returns the symptom that the tool reports the object with the underscore.
func judge(o observation) ([]string, error) {
	switch o {
	case observation{Before: report{Underscore: true}, After: report{Underscore: true, Large: true}}:
		return []string{"the tool reports an object with an underscore as lost"}, nil
	case observation{After: report{Large: true}}:
		return nil, nil
	}
	return nil, fmt.Errorf("the reports: %+v", o)
}
