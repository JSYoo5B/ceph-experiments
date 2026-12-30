package secondary_zone_user_keys_invalid_test

import (
	"fmt"
	"net/http"
)

// result tells what the returned keys of a user are worth.
type result struct {
	Stored        bool // the first zone has the same keys
	First, Second int  // the status of a request with them in each zone
}

var valid = result{Stored: true, First: http.StatusOK, Second: http.StatusOK}

// judge returns the symptom that the second zone returned keys that the user does
// not have. control is the user that was created in the first zone.
func judge(control, got result) ([]string, error) {
	switch {
	case control != valid:
		return nil, fmt.Errorf("control not established: the user of the first zone: %+v", control)
	case got == result{Stored: false, First: http.StatusForbidden, Second: http.StatusForbidden}:
		return []string{"the second zone returned keys that both zones refuse"}, nil
	case got != valid:
		return nil, fmt.Errorf("the user of the second zone has another result: %+v", got)
	}
	return nil, nil
}
