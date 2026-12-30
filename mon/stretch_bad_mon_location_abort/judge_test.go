package stretch_bad_mon_location_abort_test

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

// crashReport returns the failed assertion that ended a monitor. It is empty if
// log does not end in an abort.
func crashReport(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	return strings.TrimSuffix(strings.TrimSpace(condition), ")")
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

// notRunning returns the monitors whose container stopped.
func notRunning(mons []monitor) []monitor {
	var ended []monitor
	for _, m := range mons {
		if !m.Running {
			ended = append(ended, m)
		}
	}
	return ended
}

// judge returns the symptom that so many of the five monitors aborted on the name
// of the datacenter that the cluster does not answer. added is the result of the
// command that adds the monitor, which a crash can leave without an answer.
// Without the symptom all monitors must run and answer. The command must have added the
// monitor, because the condition does not exist otherwise.
func judge(added, status reply, mons []monitor) ([]string, error) {
	n, err := aborted(mons, 5, "name_exists(bucket_name)")
	switch {
	case err != nil:
		return nil, err
	case added.Answered && added != succeeded:
		return nil, fmt.Errorf("condition not established: the monitor was not added: %+v", added)
	case n > 0 && !status.Answered:
		return []string{"monitors aborted on the unknown datacenter and the cluster does not answer"}, nil
	case n > 0 || status != succeeded || !added.Answered:
		return nil, fmt.Errorf("%d monitors aborted, the command has the result %+v and the status %+v", n, added, status)
	}
	return nil, nil
}
