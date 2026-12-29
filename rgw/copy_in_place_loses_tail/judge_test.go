package copy_in_place_loses_tail_test

import (
	"fmt"
	"net/http"
)

const size = 10 << 20

// object has the answers to a HEAD and a GET request. Length is the number of bytes that
// arrived, and Right tells whether they are the data.
type object struct {
	Head, Get, Length int
	Right             bool
}

// observation has the source and the target of the copy to another key, and the object
// before and after its copy onto itself.
type observation struct {
	Source, Copy, Before, After object
}

// judge returns the symptom that the object is still there, but not its data.
func judge(o observation) ([]string, error) {
	complete := object{http.StatusOK, http.StatusOK, size, true}
	switch {
	case o.Source != complete || o.Copy != complete || o.Before != complete:
		return nil, fmt.Errorf("control not established: %+v", o)
	case o.After == complete:
		return nil, nil
	case o.After.Head == http.StatusOK && o.After.Length < size:
		return []string{"a copy of an object onto itself destroys its data"}, nil
	}
	return nil, fmt.Errorf("the object after its copy: %+v", o.After)
}
