package gc_max_objs_live_increase_crash_test

import (
	"fmt"
	"strings"
)

// gateway is what the gateway showed after the deletion of an object.
type gateway struct {
	Running bool
	// Tails is the number of objects left in the data pool.
	Tails int
	// Crash is the report of the signal that ended the gateway, if its log has
	// one.
	Crash string
}

func (g gateway) collected() bool { return g == gateway{Running: true} }

// tails counts the lines of a list of RADOS objects.
func tails(list string) int { return len(strings.Fields(list)) }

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

// judge returns the symptom that a signal ended the gateway in garbage
// collection. The access behind the end of an array is undefined, so the signal
// can be a segmentation fault or an abort. Without the symptom the gateway must
// be running and must have collected everything.
func judge(g gateway) ([]string, error) {
	crashed := strings.HasPrefix(g.Crash, "*** Caught signal (Segmentation fault) **") ||
		strings.HasPrefix(g.Crash, "*** Caught signal (Aborted) **")
	switch {
	case !g.Running && crashed && strings.Contains(g.Crash, "RGWGC"):
		return []string{"the gateway crashed in garbage collection"}, nil
	case !g.collected():
		return nil, fmt.Errorf("the gateway neither crashed in garbage collection nor finished it: %+v", g)
	}
	return nil, nil
}
