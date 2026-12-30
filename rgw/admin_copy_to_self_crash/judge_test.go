package admin_copy_to_self_crash_test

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
	Body   string
	Lost   bool
}

func (r reply) refused() bool {
	return !r.Lost && r.Status == http.StatusBadRequest && r.Code == "InvalidRequest"
}

// gateway is what the gateway showed after the copy.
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

// judge returns the symptom that the copy ended the gateway with a segmentation
// fault. Without it the copy must have been refused or made, and object, the
// answer to a GET after it, must have the same bytes as before.
func judge(copied reply, g gateway, object reply) ([]string, error) {
	switch {
	case copied.Lost && !g.Running && object.Lost && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **"):
		return []string{"the gateway crashed with a segmentation fault and the copy got no answer"}, nil
	case copied.Lost || !g.Running || g.Crash != "" || object.Status != http.StatusOK || object.Body != objectData:
		return nil, fmt.Errorf("the gateway failed in another way: %+v, %+v, object %+v", copied, g, object)
	case !copied.refused() && (copied.Status != http.StatusOK || copied.Code != ""):
		return nil, fmt.Errorf("the copy was neither refused nor made: %+v", copied)
	}
	return nil, nil
}
