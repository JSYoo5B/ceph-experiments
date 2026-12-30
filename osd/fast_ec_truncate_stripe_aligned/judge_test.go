package fast_ec_truncate_stripe_aligned_test

import (
	"fmt"
	"strings"
)

// truncated is what a client saw of the truncate and the object after it.
type truncated struct {
	Answered bool `json:"answered"`
	Size     int  `json:"size"`
	// Prefix reports whether the object has the first bytes of the write.
	Prefix bool `json:"prefix"`
}

func (r truncated) done(size int) bool {
	return r.Answered && r.Size == size && r.Prefix
}

// osd is what an OSD showed after the truncate.
type osd struct {
	ID      int
	Running bool
	// Crash is the report of the signal that ended the OSD, if its log has one.
	Crash string
}

// inWritePlan reports whether the OSD aborted while it planned the write of an
// optimized pool.
func (o osd) inWritePlan() bool {
	return !o.Running && strings.HasPrefix(o.Crash, "*** Caught signal (Aborted) **") &&
		strings.Contains(o.Crash, "ECTransaction::WritePlanObj::WritePlanObj")
}

// crashReport returns the report of the signal handler of the daemon with its
// backtrace. It is empty without one.
func crashReport(log string) string {
	_, report, found := strings.Cut(log, "*** Caught signal ")
	if !found {
		return ""
	}
	report, _, _ = strings.Cut(report, " NOTE: ")
	return "*** Caught signal " + report
}

// judge returns the symptom that OSDs aborted while they planned the write.
// Without it the object must have one stripe and all three OSDs must be running.
func judge(r truncated, osds []osd) ([]string, error) {
	if len(osds) != 3 {
		return nil, fmt.Errorf("got %d OSDs, want 3", len(osds))
	}
	aborted := 0
	for _, o := range osds {
		switch {
		case o.inWritePlan():
			aborted++
		case !o.Running || o.Crash != "":
			return nil, fmt.Errorf("osd.%d ended for another reason: %+v", o.ID, o)
		}
	}
	switch {
	case aborted > 0 && !r.Answered:
		return []string{"an OSD aborted while it planned the truncate and the operation got no answer"}, nil
	case aborted > 0 || !r.done(stripe):
		return nil, fmt.Errorf("%d OSDs aborted, and the truncate ended with %+v", aborted, r)
	}
	return nil, nil
}
