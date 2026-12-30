package copy_in_place_loses_tail_test

import (
	"fmt"
	"net/http"
)

const size = 10 << 20

// object has the answers to a HEAD and a GET request. Length is the number of bytes that
// arrived, and Right tells whether the data begins with them.
type object struct {
	Head, Get, Length int
	Right             bool
}

// observation has the source and the target of the copy to another key, and the object
// before and after its copy onto itself. Again is the source after that. Tails is the number
// of RADOS objects that have the data of the object behind its start, and Left that of those
// which exist in the end.
type observation struct {
	Source, Copy, Before, After, Again object
	Tails, Left                        int
}

// judge returns the symptom that the object is still there, but not its data.
func judge(o observation) ([]string, error) {
	complete := object{http.StatusOK, http.StatusOK, size, true}
	switch {
	case o.Source != complete || o.Copy != complete || o.Before != complete:
		return nil, fmt.Errorf("control not established: %+v", o)
	case o.Tails == 0:
		return nil, fmt.Errorf("condition not established: the object has no RADOS objects for its data: %+v", o)
	case o.Again != complete:
		return nil, fmt.Errorf("the gateway does not return the other object either: %+v", o)
	case o.After == complete && o.Left == o.Tails:
		return nil, nil
	case o.After == object{http.StatusOK, http.StatusOK, o.After.Length, true} && o.After.Length < size && o.Left == 0:
		return []string{"a copy of an object onto itself destroys its data"}, nil
	}
	return nil, fmt.Errorf("the object after its copy: %+v", o)
}
