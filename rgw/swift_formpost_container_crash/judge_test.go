package swift_formpost_container_crash_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
)

// reply is the answer to a request, or Lost if the connection ended without
// one.
type reply struct {
	Status int
	Body   string
	Lost   bool
}

// lists reports whether r is a list of a container with the object name.
func (r reply) lists(name string) bool {
	return r.Status == http.StatusOK && slices.Contains(strings.Split(r.Body, "\n"), name)
}

// gateway is what the gateway showed after the form.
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

// judge returns the symptom that the form ended the gateway with a segmentation
// fault. Without it the form was either accepted, and list, the list of the
// container after it, has the file, or refused, and the list does not have it.
func judge(form reply, g gateway, list reply) ([]string, error) {
	accepted := form.Status/100 == 2 && list.lists(fileName)
	refused := form.Status/100 == 4 && list.Status == http.StatusOK && !list.lists(fileName)
	switch {
	case form.Lost && !g.Running && list.Lost && strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **"):
		return []string{"the gateway crashed with a segmentation fault and the form got no answer"}, nil
	case !g.Running || g.Crash != "" || !accepted && !refused:
		return nil, fmt.Errorf("the form neither crashed the gateway nor was accepted or refused: %+v, %+v, list %+v", form, g, list)
	}
	return nil, nil
}
