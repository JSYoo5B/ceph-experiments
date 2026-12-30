package bypass_gc_removes_shared_copy_tail_test

import (
	"fmt"
	"net/http"
)

const size = 10 << 20

// source has the answers to a HEAD and a GET request for an object. Length is the number
// of bytes that arrived, and Right tells whether the data begins with them.
type source struct {
	Head, Get, Length int
	Right             bool
}

// observation has the source whose copy went through the garbage collection, before and
// after the trigger, and the other one before and after the removal of its copy. Shared is
// the number of RADOS objects that the other one shares with its copy, and Left that of
// those which exist after the removal.
type observation struct {
	Collected, Before, Bypassed, Again source
	Shared, Left                       int
}

// judge returns the symptom that the source is still there, but not its data.
func judge(o observation) ([]string, error) {
	complete := source{http.StatusOK, http.StatusOK, size, true}
	switch {
	case o.Collected != complete || o.Before != complete:
		return nil, fmt.Errorf("control not established: %+v", o)
	case o.Shared == 0:
		return nil, fmt.Errorf("condition not established: the copy shares no data with its source: %+v", o)
	case o.Again != complete:
		return nil, fmt.Errorf("the gateway does not return the other source either: %+v", o)
	case o.Bypassed == complete && o.Left == o.Shared:
		return nil, nil
	case o.Bypassed == source{http.StatusOK, http.StatusOK, o.Bypassed.Length, true} && o.Bypassed.Length < size && o.Left == 0:
		return []string{"the removal of a copy with --bypass-gc destroys the data of its source"}, nil
	}
	return nil, fmt.Errorf("the source after the removal: %+v", o)
}
