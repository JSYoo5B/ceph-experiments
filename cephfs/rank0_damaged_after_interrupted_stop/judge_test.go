package rank0_damaged_after_interrupted_stop_test

import (
	"fmt"
	"slices"
)

// mdsMap has the ranks of the filesystem by state.
type mdsMap struct {
	In, Failed, Damaged []int
}

// stopped reports whether no rank is left.
func (m mdsMap) stopped() bool {
	return len(m.In)+len(m.Failed)+len(m.Damaged) == 0
}

// judge returns the symptom that rank 0 is damaged.
func judge(m mdsMap) ([]string, error) {
	switch {
	case m.stopped():
		return nil, nil
	case slices.Equal(m.Damaged, []int{0}):
		return []string{"rank 0 is damaged after its MDS died at the end of a stop"}, nil
	}
	return nil, fmt.Errorf("the filesystem after the interrupted stop: %+v", m)
}
