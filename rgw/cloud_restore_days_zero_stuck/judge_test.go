package cloud_restore_days_zero_stuck_test

import (
	"fmt"
	"net/http"
)

// observation has the statuses of the requests to restore the object for zero days and
// later for one day. Restored tells whether a read returned the data afterwards, and
// Ongoing whether the object still had the mark of a restore that goes on.
type observation struct {
	ZeroDays, OneDay  int
	Restored, Ongoing bool
}

// judge returns the symptom that the object stays marked and cannot be restored.
func judge(o observation) ([]string, error) {
	switch o {
	case observation{http.StatusBadRequest, http.StatusAccepted, true, false}:
		return nil, nil
	case observation{http.StatusAccepted, http.StatusConflict, false, true}:
		return []string{"a restore for zero days prevents every later restore"}, nil
	}
	return nil, fmt.Errorf("the object after the restore for zero days: %+v", o)
}
