package auth_caps_as_string_aborts_mon_test

import (
	"errors"
	"fmt"
	"strings"
)

// badType is the exception of a command argument that has another type.
const badType = "ceph::common::bad_cmd_get"

// addReply is the answer to "auth add", if there was one.
type addReply struct {
	Answered bool   `json:"answered"`
	Code     int    `json:"code"`
	Message  string `json:"message"`
}

// monitor is what a monitor showed after the command.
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

// judge returns the symptom that a monitor aborted on the type of the caps.
// Without it the command must have failed with EINVAL and all three monitors
// must still be in quorum.
func judge(reply addReply, mons []monitor) ([]string, error) {
	if len(mons) != 3 {
		return nil, fmt.Errorf("got %d monitors, want 3", len(mons))
	}
	aborted, inQuorum := 0, 0
	for _, m := range mons {
		switch {
		case !m.Running && m.Abort == badType:
			aborted++
		case !m.Running || m.Abort != "":
			return nil, fmt.Errorf("mon.%s ended for another reason: %+v", m.Name, m)
		case m.Quorum == 3:
			inQuorum++
		}
	}
	switch {
	case aborted > 0 && !reply.Answered:
		return []string{"a monitor aborted on an uncaught " + badType + " and the command got no answer"}, nil
	case aborted > 0:
		return nil, fmt.Errorf("%d monitors aborted, but the command was answered: %+v", aborted, reply)
	case inQuorum != 3:
		return nil, errors.New("a running monitor does not see all three in quorum")
	case !reply.Answered || reply.Code != -22 || !strings.Contains(reply.Message, "caps"):
		return nil, fmt.Errorf("the command was not refused for its caps: %+v", reply)
	}
	return nil, nil
}
