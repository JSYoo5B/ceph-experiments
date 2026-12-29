package ec_async_recovery_below_min_size_test

import (
	"fmt"
	"strings"
)

const (
	// none is the entry of a shard without an OSD.
	none    = 2147483647
	minSize = 3
)

// placementGroup is the part of "ceph pg ls-by-pool" that the test reads.
type placementGroup struct {
	State  string `json:"state"`
	Up     []int  `json:"up"`
	Acting []int  `json:"acting"`
	Sum    struct {
		Degraded int `json:"num_objects_degraded"`
	} `json:"stat_sum"`
}

func shards(osds []int) int {
	n := 0
	for _, osd := range osds {
		if osd != none {
			n++
		}
	}
	return n
}

func (g placementGroup) up() int     { return shards(g.Up) }
func (g placementGroup) acting() int { return shards(g.Acting) }

// judge returns the symptom that the placement group blocks a write with fewer
// acting shards than min_size, although enough are up. Without it the write must
// have an answer from an active placement group.
func judge(answered bool, g placementGroup) ([]string, error) {
	active := strings.Contains(g.State, "active")
	switch {
	case g.up() != minSize:
		return nil, fmt.Errorf("condition not established: %d shards are up, want %d: %+v", g.up(), minSize, g)
	case !answered && !active && g.acting() < minSize:
		return []string{fmt.Sprintf("%d shards are up, but only %d are acting, and a write got no answer", g.up(), g.acting())}, nil
	case !answered || !active || g.acting() < minSize:
		return nil, fmt.Errorf("the write has the answer %t, but the placement group is: %+v", answered, g)
	}
	return nil, nil
}
