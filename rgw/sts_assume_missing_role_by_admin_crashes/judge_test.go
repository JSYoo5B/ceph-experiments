package sts_assume_missing_role_by_admin_crashes_test

import (
	"fmt"
	"net/http"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	Code   string
	Lost   bool
}

func (r reply) noSuchRole() bool {
	return !r.Lost && r.Status == http.StatusNotFound && r.Code == "NoSuchEntity"
}

// gateway is what the gateway showed after the trigger.
type gateway struct {
	Running bool
	// Crash is the report of the signal that ended the gateway, if its log has
	// one.
	Crash string
}

// crashReport returns the report of the signal handler of the daemon with its
// backtrace. It is empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}

// judge returns the symptom that the request ended the gateway with a
// segmentation fault. Without it the gateway must have answered that there is
// no such role, and next, the same request for the existing role, must succeed.
func judge(r reply, g gateway, next reply) ([]string, error) {
	switch {
	case r.Lost && !g.Running && next.Lost && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **"):
		return []string{"the gateway crashed with a segmentation fault and the request got no answer"}, nil
	case r.Lost || !g.Running || g.Crash != "" || next.Status != http.StatusOK:
		return nil, fmt.Errorf("the gateway failed in another way: %+v, %+v, next request %+v", r, g, next)
	case !r.noSuchRole():
		return nil, fmt.Errorf("the request was not refused for its role: %+v", r)
	}
	return nil, nil
}
