package bypass_gc_removes_shared_copy_tail_test

import (
	"fmt"
	"net/http"
)

const size = 10 << 20

// source has the answers to a HEAD and a GET request for an object. Length is the number
// of bytes that arrived, and Right tells whether they are the data.
type source struct {
	Head, Get, Length int
	Right             bool
}

// observation has the source whose copy went through the garbage collection, and the
// other one before and after the removal of its copy.
type observation struct {
	Collected, Before, Bypassed source
}

// judge returns the symptom that the source is still there, but not its data.
func judge(o observation) ([]string, error) {
	complete := source{http.StatusOK, http.StatusOK, size, true}
	switch {
	case o.Collected != complete || o.Before != complete:
		return nil, fmt.Errorf("control not established: %+v", o)
	case o.Bypassed == complete:
		return nil, nil
	case o.Bypassed.Head == http.StatusOK && o.Bypassed.Length < size:
		return []string{"the removal of a copy with --bypass-gc destroys the data of its source"}, nil
	}
	return nil, fmt.Errorf("the source after the removal: %+v", o.Bypassed)
}
