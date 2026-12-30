package acl_change_not_replicated_test

import (
	"fmt"
	"net/http"
)

// judge returns the symptom that the second zone still returns the private object
// to everybody. here and there are the status of a GET without credentials in the
// first and the second zone, and owner is the one of the owner in the second.
func judge(here, there, owner int) ([]string, error) {
	switch {
	case here != http.StatusForbidden:
		return nil, fmt.Errorf("control not established: the first zone answers a GET without credentials with %d", here)
	case owner != http.StatusOK:
		return nil, fmt.Errorf("control not established: the second zone answers a GET of the owner with %d", owner)
	case there == http.StatusOK:
		return []string{"the second zone returns the private object to everybody"}, nil
	case there != http.StatusForbidden:
		return nil, fmt.Errorf("the second zone answers a GET without credentials with %d", there)
	}
	return nil, nil
}
