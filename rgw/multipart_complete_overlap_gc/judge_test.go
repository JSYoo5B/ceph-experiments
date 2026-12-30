package multipart_complete_overlap_gc_test

import "fmt"

// observation has the statuses of both completions and of the download, and whether the
// download had the data. Refused tells whether the second completion was refused during the
// pause because the first one was still in progress.
type observation struct {
	First, Second, Download int
	Refused, Right          bool
}

// judge returns the symptom that the data of the object is gone. A second completion that
// succeeds without harm can have started after the end of the first, so it shows nothing.
func judge(o observation) ([]string, error) {
	switch {
	case o.First == 200 && o.Second == 200 && !o.Refused && o.Download == 404:
		return []string{"the second completion has deleted the data of the object"}, nil
	case o.First == 200 && o.Second == 500 && o.Refused && o.Download == 200 && o.Right:
		return nil, nil
	}
	return nil, fmt.Errorf("two completions: %+v", o)
}
