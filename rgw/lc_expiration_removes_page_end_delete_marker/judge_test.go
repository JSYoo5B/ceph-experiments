package lc_expiration_removes_page_end_delete_marker_test

import (
	"fmt"
	"net/http"
)

// state is what a bucket shows about the deleted object: whether it has the
// delete marker, and the status of a GET.
type state struct {
	Marker bool
	Status int
}

var (
	kept = state{Marker: true, Status: http.StatusNotFound}
	back = state{Status: http.StatusOK}
)

// judge returns the symptom that the marker at the end of the page is gone and
// the object can be read again. The marker in the middle of a page is the
// control and must be there.
func judge(middle, end state) ([]string, error) {
	switch {
	case middle != kept:
		return nil, fmt.Errorf("control not established: the delete marker in the middle of a page: %+v", middle)
	case end == back:
		return []string{"lifecycle removed the delete marker at the end of a page and the deleted object can be read"}, nil
	case end != kept:
		return nil, fmt.Errorf("the object at the end of the page is neither deleted nor back: %+v", end)
	}
	return nil, nil
}
