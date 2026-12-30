package ec_truncate_zero_then_up_abort_test

import (
	"fmt"
	"strings"
)

// truncated is what a client saw of the two truncates and the object after
// them.
type truncated struct {
	Answered bool `json:"answered"`
	Size     int  `json:"size"`
	Zeros    bool `json:"zeros"`
}

func (r truncated) done() bool {
	return r.Answered && r.Size == 4096 && r.Zeros
}

// osd is what an OSD showed after the operation.
type osd struct {
	ID      int
	Running bool
	// Assertion is the assertion that ended the OSD, if its log shows one.
	Assertion string
}

// failedAssertion returns the failed assertion in log if the signal handler of
// the daemon reports the abort after it.
func failedAssertion(log string) string {
	_, after, found := strings.Cut(log, "FAILED ceph_assert(")
	if !found || !strings.Contains(after, "*** Caught signal (Aborted) **") {
		return ""
	}
	line, _, _ := strings.Cut(after, "\n")
	return "ceph_assert(" + line
}

// judge returns the symptom that OSDs aborted on the sizes of the truncates.
// Without it the operation must be done and all three OSDs must be running.
func judge(r truncated, osds []osd) ([]string, error) {
	if len(osds) != 3 {
		return nil, fmt.Errorf("got %d OSDs, want 3", len(osds))
	}
	aborted := 0
	for _, o := range osds {
		switch {
		case !o.Running && strings.HasPrefix(o.Assertion, "ceph_assert(op.truncate->first == op.truncate->second)"):
			aborted++
		case !o.Running || o.Assertion != "":
			return nil, fmt.Errorf("osd.%d ended for another reason: %+v", o.ID, o)
		}
	}
	switch {
	case aborted > 0 && !r.Answered:
		return []string{"an OSD aborted on the sizes of the truncates and the operation got no answer"}, nil
	case aborted > 0 || !r.done():
		return nil, fmt.Errorf("%d OSDs aborted, and the operation ended with %+v", aborted, r)
	}
	return nil, nil
}
