package rank0_damaged_after_interrupted_stop_test

import (
	"fmt"
	"slices"
	"strings"
)

// mdsMap has the ranks of the filesystem by state.
type mdsMap struct {
	In, Failed, Damaged []int
}

// stopped reports whether no rank is left.
func (m mdsMap) stopped() bool {
	return len(m.In)+len(m.Failed)+len(m.Damaged) == 0
}

const (
	// killPoint is the assertion with which mds_kill_shutdown_at ends the MDS.
	killPoint = "FAILED ceph_assert(kill_shutdown_at != KILL_SHUTDOWN_AT::SHUTDOWN_EMPTYSUBTREES)"
	// noSubtree is the reason that the next MDS logs for the damage.
	noSubtree = "No subtrees found for root MDS rank!"
)

// judge returns the symptom that rank 0 is damaged because the journal has no subtree. log
// is that of the MDS that took over.
func judge(m mdsMap, log string) ([]string, error) {
	switch {
	case m.stopped():
		return nil, nil
	case slices.Equal(m.Damaged, []int{0}) && strings.Contains(log, noSubtree):
		return []string{"rank 0 is damaged after its MDS died at the end of a stop"}, nil
	}
	return nil, fmt.Errorf("the filesystem after the interrupted stop: %+v, without a subtree: %t", m, strings.Contains(log, noSubtree))
}
