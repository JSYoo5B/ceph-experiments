package post_object_policy_crash_test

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

// stored is the answer to a GET of an object with the bytes of the form.
var stored = reply{Status: http.StatusOK, Body: data}

// gateway is what the gateway showed after the upload.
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

// judge returns the symptom that the upload ended the gateway with a
// segmentation fault. Without it the upload must have succeeded, and object,
// the answer to a GET after it, must have the bytes of the form.
func judge(upload reply, g gateway, object reply) ([]string, error) {
	switch {
	case upload.Lost && !g.Running && object.Lost && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **"):
		return []string{"the gateway crashed with a segmentation fault and the upload got no answer"}, nil
	case upload.Lost || upload.Status != http.StatusNoContent || !g.Running || g.Crash != "" || object != stored:
		return nil, fmt.Errorf("the upload neither crashed the gateway nor stored the object: %+v, %+v, object %+v", upload, g, object)
	}
	return nil, nil
}
