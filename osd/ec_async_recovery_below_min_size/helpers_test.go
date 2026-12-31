package ec_async_recovery_below_min_size

import "testing"

func TestPlacementGroup(t *testing.T) {
	all, three, two := []int{0, 1, 2, 3}, []int{0, 1, none, 3}, []int{0, 1, none, none}
	for name, c := range map[string]struct {
		state            string
		up, acting       []int
		degraded         int
		wantUp, wantActs int
		active, peered   bool
		behind           bool
	}{
		"all shards are there":       {"active+clean", all, all, 0, 4, 4, true, false, false},
		"one is down":                {"active+undersized+degraded", three, three, 21, 3, 3, true, false, false},
		"one is down and one behind": {"active+undersized+degraded", three, three, 41, 3, 3, true, false, true},
		"the one behind is left out": {"undersized+degraded+peered", three, two, 41, 3, 2, false, true, true},
		"it is still peering":        {"remapped+peering", three, two, 41, 3, 2, false, false, true},
		"a state contains the other": {"activating", two, two, 42, 2, 2, false, false, true},
	} {
		g := placementGroup{State: c.state, Up: c.up, Acting: c.acting}
		g.Sum.Objects, g.Sum.Degraded = 21, c.degraded
		if g.up() != c.wantUp || g.acting() != c.wantActs || g.has("active") != c.active || g.has("peered") != c.peered || g.behind() != c.behind {
			t.Errorf("%s: up %d, acting %d, active %t, peered %t, behind %t", name, g.up(), g.acting(), g.has("active"), g.has("peered"), g.behind())
		}
	}
}
