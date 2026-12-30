package unknown_retention_period_prunes_all_test

import (
	"fmt"
	"strings"
)

// old is the number of old scheduled snapshots of each directory.
const old = 5

// snapshots counts the old scheduled snapshots that are left, and reports whether the one
// without a schedule is.
type snapshots struct {
	Old    int
	Manual bool
}

// answer is what the module did with a retention.
type answer string

const (
	accepted answer = "accepted"
	refused  answer = "refused"
	failed   answer = "failed"
)

// newAnswer reads the answer to the retention 2T. The exit status is the same for a missing
// schedule, so only the message tells that the module refused the period.
func newAnswer(code int, output string) answer {
	switch {
	case code == 0:
		return accepted
	case strings.Contains(output, "Retention spec 2T is invalid"):
		return refused
	}
	return failed
}

// observation has the snapshots of both directories and the answer to the command with the
// unknown period.
type observation struct {
	Answer           answer
	Control, Unknown snapshots
}

// judge returns the symptom that the unknown period deletes all scheduled snapshots.
func judge(o observation) ([]string, error) {
	all := snapshots{old, true}
	switch {
	case o.Control != all:
		return nil, fmt.Errorf("control not established: the snapshots with a known period: %+v", o.Control)
	case o.Answer == accepted && o.Unknown == snapshots{0, true}:
		return []string{"a retention with an unknown period deletes all scheduled snapshots"}, nil
	case o.Answer != refused || o.Unknown != all:
		return nil, fmt.Errorf("the unknown period: %s, %+v", o.Answer, o.Unknown)
	}
	return nil, nil
}
