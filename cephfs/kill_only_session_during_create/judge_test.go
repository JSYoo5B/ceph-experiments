package kill_only_session_during_create_test

import (
	"fmt"
	"strings"
)

// kill is what the program saw. Waited reports whether a create waited for the
// journal, and Killing whether the MDS had the session in this state before the journal
// went on. Ended reports whether the MDS answered that the session has ended, which
// comes after its answer to the create.
type kill struct {
	Sessions int  `json:"sessions"`
	Waited   bool `json:"waited"`
	Killing  bool `json:"killing"`
	Ended    bool `json:"ended"`
}

// daemon is what the MDS showed. Crash is the report in its log, if it has one.
type daemon struct {
	Running bool
	Crash   string
}

// crashReport returns the failed assertion that ended a daemon. It is empty if log
// does not end in an abort.
func crashReport(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	condition, _, _ := strings.Cut(after, "\n")
	return strings.TrimSuffix(strings.TrimSpace(condition), ")")
}

// judge returns the symptom that the MDS aborted because it counted no session. An MDS
// that runs must have ended the session. One that aborted cannot answer that.
func judge(k kill, mds daemon) ([]string, error) {
	switch {
	case k.Sessions != 1 || !k.Waited || !k.Killing:
		return nil, fmt.Errorf("condition not established: %+v", k)
	case mds == daemon{Crash: "sessions != 0"}:
		return []string{"the MDS aborts when it answers the create"}, nil
	case mds != daemon{Running: true}:
		return nil, fmt.Errorf("the MDS ended for another reason: %+v", mds)
	case !k.Ended:
		return nil, fmt.Errorf("the MDS runs, but did not end the session: %+v", k)
	}
	return nil, nil
}
