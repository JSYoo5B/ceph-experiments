package object_lock_days_overflow_test

import (
	"fmt"
	"net/http"
	"time"
)

// clockError is how far the clocks of the test and of the gateway may differ.
const clockError = time.Minute

// outcome is the retention of a version and what a DELETE of the version did.
type outcome struct {
	// Stored is the time of the upload and Until the end of the retention.
	Stored, Until time.Time
	Delete        int
	Code          string
	Exists        bool
}

// kept reports whether the version is locked for days and still there.
func (o outcome) kept(days int) bool {
	off := o.Until.Sub(o.Stored) - time.Duration(days)*24*time.Hour
	return off.Abs() <= clockError && o.Delete == http.StatusForbidden && o.Code == "AccessDenied" && o.Exists
}

// judge returns the symptoms that the retention ended by the time of the upload
// and that the version was deleted. The date itself is not compared: it follows
// from the conversion of a negative number, which differs between processors.
// Without the symptoms the version must be kept for farDays.
func judge(o outcome) ([]string, error) {
	switch {
	case o.Until.Before(o.Stored.Add(clockError)) && o.Delete == http.StatusNoContent && !o.Exists:
		return []string{
			"the default retention of 25000 days ended by the time of the upload",
			"the version in compliance mode was deleted",
		}, nil
	case !o.kept(farDays):
		return nil, fmt.Errorf("the version was neither kept for %d days nor deleted after a wrapped date: %+v", farDays, o)
	}
	return nil, nil
}
