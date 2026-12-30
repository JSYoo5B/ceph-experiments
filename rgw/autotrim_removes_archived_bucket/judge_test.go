package autotrim_removes_archived_bucket_test

import (
	"fmt"
	"strings"
)

// refusal is in the output of the corrected command in a zone that exports no data.
const refusal = "This zone's sync module does not export data"

// observation has the exit status and the output of the last trim in the archive zone, and the
// number of instances of the bucket before and after. Marked tells whether the normal zone has
// marked its instance as deleted, which only the versions do whose trim can remove an instance.
// Removable is the number of instances with this mark in the archive zone before the trim.
type observation struct {
	Marked                bool
	Removable, Kept, Left int
	Exit                  int
	Output                string
}

// judge returns the symptom that the trim has removed an instance.
func judge(o observation) ([]string, error) {
	const notPermitted = 1
	switch {
	case o.Marked != (o.Removable > 0):
		return nil, fmt.Errorf("condition not established: the archive zone has another mark than the normal one: %+v", o)
	case o.Exit == 0 && o.Left < o.Kept:
		return []string{"the trim removes an instance of a bucket that the archive zone keeps"}, nil
	case o.Kept > 0 && o.Left == o.Kept && (o.Exit == 0 || o.Exit == notPermitted && strings.Contains(o.Output, refusal)):
		return nil, nil
	}
	return nil, fmt.Errorf("the trim in the archive zone: %+v", o)
}
