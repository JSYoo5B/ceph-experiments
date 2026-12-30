package opa_authorization_bucket_request_crash_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// reply is the answer to a request, or Lost if there was none.
type reply struct {
	Status int
	Code   string
	Lost   bool
}

// gateway is what the gateway showed after the requests.
type gateway struct {
	Running bool
	// Asked reports whether it asked the OPA server about both requests.
	Asked bool
	// Crash is the report of the signal that ended the gateway, if its log has
	// one.
	Crash string
}

// wasAsked reports whether log, the JSON lines of the OPA server, has a request.
func wasAsked(log, method, uri string) bool {
	for line := range strings.Lines(log) {
		var asked struct{ Method, URI string }
		if json.Unmarshal([]byte(line), &asked) == nil && asked.Method == method && asked.URI == uri {
			return true
		}
	}
	return false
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

// judge returns the symptom that the list of buckets or the creation of one
// ended the gateway with a segmentation fault. Without it both must have
// succeeded after the gateway asked the OPA server about them.
func judge(list, create reply, g gateway) ([]string, error) {
	switch {
	case create.Lost && !g.Running && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **"):
		request := "creation of a bucket"
		if list.Lost {
			request = "list of buckets"
		}
		return []string{"the gateway crashed with a segmentation fault on the " + request}, nil
	case list.Status != http.StatusOK || create.Status != http.StatusOK || !g.Running || !g.Asked || g.Crash != "":
		return nil, fmt.Errorf("the requests neither crashed the gateway nor succeeded with OPA: list %+v, create %+v, %+v", list, create, g)
	}
	return nil, nil
}
