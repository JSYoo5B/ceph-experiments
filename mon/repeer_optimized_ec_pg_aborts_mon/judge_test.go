package repeer_optimized_ec_pg_aborts_mon_test

import (
	"fmt"
	"strings"
)

// reply is the answer to a command, if there was one.
type reply struct {
	Answered bool
	ExitCode int
}

var succeeded = reply{Answered: true}

// monitor is what a monitor showed. Crash is the report in its log, if it has
// one.
type monitor struct {
	Running bool
	Crash   string
}

// crashReport returns the report of the signal handler with the stack. It is
// empty if the monitor did not abort.
func crashReport(log string) string {
	if i := strings.Index(log, "*** Caught signal (Aborted) **"); i >= 0 {
		return log[i:min(len(log), i+4096)]
	}
	return ""
}

// aborted counts the monitors that ended with a crash report that names cause.
// Every other one must run.
func aborted(mons []monitor, want int, cause string) (int, error) {
	n := 0
	for _, m := range mons {
		switch {
		case m.Running && m.Crash == "":
		case !m.Running && strings.Contains(m.Crash, cause):
			n++
		default:
			return 0, fmt.Errorf("a monitor ended for another reason: %+v", m)
		}
	}
	if len(mons) != want {
		return 0, fmt.Errorf("got %d monitors, want %d", len(mons), want)
	}
	return n, nil
}

// judge returns the symptom that monitors aborted while they read the temporary
// mapping and the command got no answer. Without it the command must have
// succeeded and all monitors must run.
func judge(r reply, mons []monitor) ([]string, error) {
	n, err := aborted(mons, 3, "pgtemp_undo_primaryfirst")
	switch {
	case err != nil:
		return nil, err
	case n > 0 && !r.Answered:
		return []string{"monitors aborted on the temporary mapping and the command got no answer"}, nil
	case n > 0 || r != succeeded:
		return nil, fmt.Errorf("%d monitors aborted, but the command has the result %+v", n, r)
	}
	return nil, nil
}
