package lc_expiry_versioning_suspended_test

import (
	"fmt"
	"net/http"
)

// state is the status of a GET of the object and whether the list of its bucket
// has it.
type state struct {
	Status int
	Listed bool
}

var gone = state{Status: http.StatusNotFound}

// judge returns the symptom that the bucket with suspended versioning still lists
// the object. A GET can find it or not, which the symptom names. The object without
// versioning is the control and must be gone.
func judge(plain, suspended state) ([]string, error) {
	switch {
	case plain != gone:
		return nil, fmt.Errorf("control not established: the expired object without versioning: %+v", plain)
	case suspended.Listed && (suspended.Status == http.StatusOK || suspended.Status == http.StatusNotFound):
		return []string{fmt.Sprintf("the expired object with suspended versioning is still listed, and a GET has the status %d", suspended.Status)}, nil
	case suspended != gone:
		return nil, fmt.Errorf("the object with suspended versioning is not listed, but not gone: %+v", suspended)
	}
	return nil, nil
}
