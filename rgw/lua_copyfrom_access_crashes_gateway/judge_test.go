package lua_copyfrom_access_crashes_gateway_test

import (
	"fmt"
	"strings"
)

// gateway is what the gateway showed after a request.
type gateway struct {
	Running bool
	// Logged reports whether the script logged the message for the request.
	Logged bool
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

// judge returns the symptom that the script ended the gateway with a
// segmentation fault. The answer to the copy does not matter then, because the
// script runs after the operation. Without the symptom the copy must have
// succeeded and the script must have logged the source.
func judge(copied bool, g gateway) ([]string, error) {
	switch {
	case !g.Running && !g.Logged && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **"):
		return []string{"the gateway crashed with a segmentation fault when the script read the source of the copy"}, nil
	case !copied || !g.Running || !g.Logged || g.Crash != "":
		return nil, fmt.Errorf("the script neither crashed the gateway nor logged the source: copied %t, %+v", copied, g)
	}
	return nil, nil
}
