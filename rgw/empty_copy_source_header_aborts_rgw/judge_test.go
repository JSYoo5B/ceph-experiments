package empty_copy_source_header_aborts_rgw_test

import (
	"fmt"
	"net/http"
	"strings"
)

// putReply is the answer to the PUT, or Lost if the connection ended without
// one.
type putReply struct {
	Status int
	Code   string
	Lost   bool
}

// gateway is what the gateway showed after the PUT.
type gateway struct {
	Running bool
	// Assertion is the failed check of the C++ library that ended the gateway,
	// if its log shows one.
	Assertion string
}

// failedAssertion returns the line of log in which the C++ library reports a
// failed check, if the signal handler of the daemon reports the abort after it.
func failedAssertion(log string) string {
	before, after, found := strings.Cut(log, "Assertion '")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	line, _, _ := strings.Cut(after, "\n")
	return before[strings.LastIndex(before, "\n")+1:] + "Assertion '" + line
}

// judge returns the symptom that the PUT aborted the gateway while it read a
// string view. Without it the gateway must have refused the PUT and must still
// serve the source object.
func judge(reply putReply, g gateway, serves bool) ([]string, error) {
	switch {
	case reply.Lost && !g.Running && !serves && strings.Contains(g.Assertion, "string_view"):
		return []string{"the gateway aborted on a character of an empty string view and the PUT got no answer"}, nil
	case reply.Lost || !g.Running || g.Assertion != "" || !serves:
		return nil, fmt.Errorf("the gateway failed in another way: %+v, %+v, serves the source: %t", reply, g, serves)
	case reply.Status != http.StatusBadRequest || reply.Code != "InvalidArgument":
		return nil, fmt.Errorf("the PUT was not refused for its header: %+v", reply)
	}
	return nil, nil
}
