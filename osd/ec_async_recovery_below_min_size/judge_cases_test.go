package ec_async_recovery_below_min_size_test

import "testing"

func TestJudge(t *testing.T) {
	up := []int{0, 1, none, 3}
	group := func(state string, up, acting []int) placementGroup {
		g := placementGroup{State: state, Up: up, Acting: acting}
		g.Sum.Objects, g.Sum.Degraded = 21, 41
		return g
	}
	recovered := group("active+undersized+degraded", up, up)
	recovered.Sum.Degraded = 21
	for name, c := range map[string]struct {
		answered              bool
		group                 placementGroup
		reproduced, wantError bool
	}{
		"it is active":             {true, group("active+undersized+degraded", up, up), false, false},
		"it blocks the write":      {false, group("undersized+degraded+peered", up, []int{0, 1, none, none}), true, false},
		"it blocks for a reason":   {false, group("active+undersized+degraded", up, up), false, true},
		"it is still peering":      {false, group("remapped+peering", up, []int{0, 1, none, none}), false, true},
		"the shard has recovered":  {true, recovered, false, true},
		"it was active afterwards": {false, group("active", up, []int{0, 1, none, none}), false, true},
		"too few are up":           {false, group("peered", []int{0, 1, none, none}, []int{0, 1, none, none}), false, true},
		"all are up":               {true, group("active", []int{0, 1, 2, 3}, []int{0, 1, 2, 3}), false, true},
	} {
		symptoms, err := judge(c.answered, c.group)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
