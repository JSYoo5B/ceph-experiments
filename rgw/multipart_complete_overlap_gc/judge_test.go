package multipart_complete_overlap_gc_test

import "fmt"

// observation has the statuses of both completions and of the download, and whether the
// download had the data.
type observation struct {
	First, Second, Download int
	Right                   bool
}

// judge returns the symptom that the data of the object is gone.
func judge(o observation) ([]string, error) {
	switch {
	case o.First == 200 && o.Second == 200 && o.Download == 404:
		return []string{"the second completion has deleted the data of the object"}, nil
	case o.First == 200 && o.Second != 0 && o.Download == 200 && o.Right:
		return nil, nil
	}
	return nil, fmt.Errorf("two completions: %+v", o)
}
