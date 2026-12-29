package health_mute_bad_ttl_abort_test

import (
	"errors"
	"fmt"
	"strings"
)

// muteReply is the answer to a mute, if there was one.
type muteReply struct {
	Answered bool
	ExitCode int
	Stderr   string
}

// monitor is what a monitor showed after the mute.
type monitor struct {
	Name    string
	Running bool
	// Quorum is the number of monitors that a running one sees in quorum.
	Quorum int
	// Abort is the exception that ended the monitor, if its log shows one.
	Abort string
}

// abortCause returns the exception that the C++ runtime names in log before the
// signal handler of the daemon reports the abort. It is empty without both.
func abortCause(log string) string {
	_, after, thrown := strings.Cut(log, "terminate called after throwing an instance of '")
	cause, after, _ := strings.Cut(after, "'")
	if !thrown || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	return cause
}

// judge returns the symptom that the leader aborted on the invalid duration.
// Without it the command must have failed with EINVAL and all three monitors
// must still be in quorum.
func judge(leader string, reply muteReply, mons []monitor) ([]string, error) {
	if len(mons) != 3 {
		return nil, fmt.Errorf("got %d monitors, want 3", len(mons))
	}
	led, aborted, inQuorum := false, 0, 0
	for _, m := range mons {
		switch {
		case !m.Running && m.Abort == "std::invalid_argument":
			aborted++
			led = led || m.Name == leader
		case !m.Running || m.Abort != "":
			return nil, fmt.Errorf("mon.%s ended for another reason: %+v", m.Name, m)
		case m.Quorum == 3:
			inQuorum++
		}
	}
	switch {
	case led && !reply.Answered:
		return []string{"the leading monitor aborted on an uncaught std::invalid_argument and the mute got no answer"}, nil
	case aborted > 0:
		return nil, fmt.Errorf("%d monitors aborted, leader mon.%s among them: %t, reply %+v", aborted, leader, led, reply)
	case inQuorum != 3:
		return nil, errors.New("a running monitor does not see all three in quorum")
	case !reply.Answered || reply.ExitCode != 22 || !strings.Contains(reply.Stderr, "invalid duration: 1zz"):
		return nil, fmt.Errorf("the mute was not refused for its duration: %+v", reply)
	}
	return nil, nil
}
