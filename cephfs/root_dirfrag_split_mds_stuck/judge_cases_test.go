package root_dirfrag_split_mds_stuck_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		fragments             int
		state                 state
		reproduced, wantError bool
	}{
		"the split was refused":    {1, healthy, false, false},
		"it was split and is back": {2, healthy, false, false},
		"it hangs":                 {2, state{Rank: "up:rejoin"}, true, false},
		"no MDS has the rank":      {2, state{Rank: "none"}, true, false},
		"it hangs without a split": {1, state{Rank: "up:rejoin"}, false, true},
		"files are missing":        {2, state{Rank: "up:active"}, false, true},
		"it has no fragments":      {0, healthy, false, true},
	} {
		symptoms, err := judge(c.fragments, c.state)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
