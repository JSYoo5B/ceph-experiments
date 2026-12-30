package swift_static_website_index_crash_test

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

// served is the answer with the page.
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

// judge returns the symptom that the request for the container ended the
// gateway with a segmentation fault. Without it the container must have served
// the page, and object, the answer for the page under its name after it, too.
func judge(site reply, g gateway, object reply) ([]string, error) {
	switch {
	case site.Lost && !g.Running && object.Lost && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **"):
		return []string{"the gateway crashed with a segmentation fault and the request got no answer"}, nil
	case site != served || !g.Running || g.Crash != "" || object != served:
		return nil, fmt.Errorf("the container neither crashed the gateway nor served the page: %+v, %+v, object %+v", site, g, object)
	}
	return nil, nil
}
