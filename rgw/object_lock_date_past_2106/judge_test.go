package object_lock_date_past_2106_test

import (
	"fmt"
	"net/http"
	"time"
)

// outcome is the retention that a locked version shows and what a DELETE of the
// version did.
type outcome struct {
	Date   time.Time
	Delete int
	Code   string
	Exists bool
}

// kept reports whether the version is locked until date and still there.
func (o outcome) kept(date time.Time) bool {
	return o.Date.Equal(date) && o.Delete == http.StatusForbidden && o.Code == "AccessDenied" && o.Exists
}

// judge returns the symptoms that the version locked until farDate shows a date
// before now and was deleted. Without them it must be kept.
func judge(o outcome, now time.Time) ([]string, error) {
	switch {
	case o.Date.Before(now) && o.Delete == http.StatusNoContent && !o.Exists:
		return []string{
			"a retention until 2124 is stored as a date in the past",
			"the version in compliance mode was deleted",
		}, nil
	case !o.kept(farDate):
		return nil, fmt.Errorf("the version was neither kept until 2124 nor deleted after a wrapped date: %+v", o)
	}
	return nil, nil
}
