package ok_to_stop_checks_only_last_osd_test

import (
	"fmt"
	"strings"
)

// answer is the result of ceph osd ok-to-stop: whether the stop is safe, or refused as busy.
// Another result has neither.
type answer struct {
	Safe, Refused bool
	Output        string
}

// exitBusy is the exit status for EBUSY.
const exitBusy = 16

func parseAnswer(exit int, output string) answer {
	return answer{exit == 0, exit == exitBusy && strings.Contains(output, "EBUSY"), output}
}

// observation has the answers for the first two and the last two OSDs of the acting set, and
// the state of the placement group after the stop of the first two.
type observation struct {
	First, Last answer
	State       string
}

// judge returns the symptom that the stop of the first two OSDs is called safe, although the
// placement group is inactive after it. Without it both must be refused.
func judge(o observation) ([]string, error) {
	inactive := o.State != "" && !strings.Contains(o.State, "active")
	switch {
	case !inactive:
		return nil, fmt.Errorf("the placement group is not inactive after the stop: %+v", o)
	case !o.Last.Refused:
		return nil, fmt.Errorf("the stop of the last two OSDs is not refused: %+v", o)
	case o.First.Safe:
		return []string{"ceph osd ok-to-stop calls the stop of two OSDs safe that makes a placement group inactive"}, nil
	case !o.First.Refused:
		return nil, fmt.Errorf("the stop of the first two OSDs is neither safe nor refused: %+v", o)
	}
	return nil, nil
}
