package kill_only_session_during_create_test

import (
	"fmt"
	"strings"
)

// kill is what the program saw. Waited reports whether a create waited for the
// journal, and Blocklisted whether the MDS had begun to end the session.
type kill struct {
	Sessions    int  `json:"sessions"`
	Waited      bool `json:"waited"`
	Blocklisted bool `json:"blocklisted"`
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

// judge returns the symptom that the MDS aborted because it counted no session.
func judge(mds daemon) ([]string, error) {
	switch mds {
	case daemon{Running: true}:
		return nil, nil
	case daemon{Crash: "sessions != 0"}:
		return []string{"the MDS aborts when it answers the create"}, nil
	}
	return nil, fmt.Errorf("the MDS ended for another reason: %+v", mds)
}
