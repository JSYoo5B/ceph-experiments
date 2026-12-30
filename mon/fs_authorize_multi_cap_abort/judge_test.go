package fs_authorize_multi_cap_abort_test

import (
	"fmt"
	"strings"
)

// bothPaths are the capabilities of the client after the command. The monitor
// drops the slash of /dir when it merges them with the ones the client has.
const bothPaths = "allow rw fsname=tc-a, allow rw fsname=tc-b, allow rw fsname=tc-b path=dir"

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

// judge returns the symptom that monitors aborted because the command has two
// paths and that it got no answer. Without it the client must have both paths and
// all monitors must run.
func judge(r reply, caps string, mons []monitor) ([]string, error) {
	n, err := aborted(mons, 3, "newcap.grants.size() == 1")
	switch {
	case err != nil:
		return nil, err
	case n > 0 && !r.Answered:
		return []string{"monitors aborted on the second path and the command got no answer"}, nil
	case n > 0 || r != succeeded:
		return nil, fmt.Errorf("%d monitors aborted, but the command has the result %+v", n, r)
	case caps != bothPaths:
		return nil, fmt.Errorf("the client has the capabilities %q", caps)
	}
	return nil, nil
}
