package dot_keys_not_replicated_test

import (
	"fmt"
	"net/http"
)

// objects has the status of a GET of each object, whose data was compared.
type objects struct {
	Dot, DotDot, Ordinary int
}

var (
	all      = objects{http.StatusOK, http.StatusOK, http.StatusOK}
	ordinary = objects{http.StatusNotFound, http.StatusNotFound, http.StatusOK}
)

// judge returns the symptom that the second zone does not have the two objects.
// here and there are the objects of the first and the second zone.
func judge(here, there objects) ([]string, error) {
	switch {
	case here != all:
		return nil, fmt.Errorf("control not established: the first zone has %+v", here)
	case there == ordinary:
		return []string{`the second zone does not get the objects "." and ".."`}, nil
	case there != all:
		return nil, fmt.Errorf("the second zone has %+v", there)
	}
	return nil, nil
}
