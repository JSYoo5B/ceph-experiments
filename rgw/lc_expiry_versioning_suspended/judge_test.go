package lc_expiry_versioning_suspended_test

import (
	"fmt"
	"net/http"
)

// state is the status of a GET of the object, whether the list of its bucket has
// it, and whether the data pool has its head object.
type state struct {
	Status         int
	Listed, Stored bool
}

var gone = state{Status: http.StatusNotFound}

// judge returns the symptom that the bucket with suspended versioning still lists
// the object and its data is still stored. An entry in the list without the data
// is another defect. A GET can find it or not, which the symptom names. The object without
// versioning is the control and must be gone.
func judge(plain, suspended state) ([]string, error) {
	switch {
	case plain != gone:
		return nil, fmt.Errorf("control not established: the expired object without versioning: %+v", plain)
	case suspended.Listed && suspended.Stored && (suspended.Status == http.StatusOK || suspended.Status == http.StatusNotFound):
		return []string{fmt.Sprintf("the expired object with suspended versioning is still listed and stored, and a GET has the status %d", suspended.Status)}, nil
	case suspended != gone:
		return nil, fmt.Errorf("the object with suspended versioning is neither unchanged nor gone: %+v", suspended)
	}
	return nil, nil
}
