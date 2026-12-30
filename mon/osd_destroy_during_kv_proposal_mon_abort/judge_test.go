package osd_destroy_during_kv_proposal_mon_abort_test

import (
	"fmt"
	"strings"
)

// reply is the answer to a command.
type reply struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Refused int    `json:"refused"` // how often the answer was EAGAIN before this one
}

// replies are the answers to the two commands. One without an answer is nil.
type replies struct {
	Set     *reply `json:"set"`
	Destroy *reply `json:"destroy"`
}

func (r replies) String() string {
	text := func(r *reply) string {
		if r == nil {
			return "no answer"
		}
		return fmt.Sprintf("%+v", *r)
	}
	return "config-key set: " + text(r.Set) + ", osd destroy: " + text(r.Destroy)
}

// monitor is what the leader showed. Crash is the report in its log, if it has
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

// judge returns the symptom that the leader aborted because it had nothing to
// propose. What the other monitors then answer does not matter. Without the
// symptom the leader must run and both commands must have succeeded.
func judge(r replies, leader monitor) ([]string, error) {
	switch {
	case !leader.Running && leader.Crash == "have_pending":
		return []string{"the leader aborted on the destruction of an OSD"}, nil
	case !leader.Running || leader.Crash != "":
		return nil, fmt.Errorf("the leader ended for another reason: %+v", leader)
	case r.Set == nil || r.Set.Code != 0 || r.Destroy == nil || r.Destroy.Code != 0:
		return nil, fmt.Errorf("the leader runs, but a command failed: %v", r)
	case r.Destroy.Refused == 0:
		return nil, fmt.Errorf("condition not established: no other change was on its way: %v", r)
	}
	return nil, nil
}
