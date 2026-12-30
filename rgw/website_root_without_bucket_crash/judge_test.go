package website_root_without_bucket_crash_test

import (
	"fmt"
	"net/http"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// served is the answer with the index document.
var served = reply{Status: http.StatusOK, Body: page}

// gateway is what the gateway showed after the request.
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

// judge returns the symptom that the request without a bucket ended the gateway
// with a segmentation fault. Without it the request must have got a client
// error, and index, the answer for the bucket after it, must be the page.
func judge(root reply, g gateway, index reply) ([]string, error) {
	switch {
	case root.Lost && !g.Running && index.Lost && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **"):
		return []string{"the gateway crashed with a segmentation fault and the request got no answer"}, nil
	case root.Lost || !g.Running || g.Crash != "" || index != served:
		return nil, fmt.Errorf("the gateway failed in another way: %+v, %+v, index %+v", root, g, index)
	case root.Status < 400 || root.Status > 499:
		return nil, fmt.Errorf("the request without a bucket got no client error: %+v", root)
	}
	return nil, nil
}
