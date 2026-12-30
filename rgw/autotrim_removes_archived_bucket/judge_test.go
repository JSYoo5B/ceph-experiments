package autotrim_removes_archived_bucket_test

import "fmt"

// observation has the exit status of the last trim in the archive zone, and the number of
// instances of the bucket before and after.
type observation struct {
	Exit, Kept, Left int
}

// judge returns the symptom that the trim has removed an instance.
func judge(o observation) ([]string, error) {
	switch {
	case o.Exit == 0 && o.Left < o.Kept:
		return []string{"the trim removes an instance of a bucket that the archive zone keeps"}, nil
	case o.Kept > 0 && o.Left == o.Kept:
		return nil, nil
	}
	return nil, fmt.Errorf("the trim in the archive zone: %+v", o)
}
