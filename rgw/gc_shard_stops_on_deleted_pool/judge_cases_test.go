package gc_shard_stops_on_deleted_pool_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		before, after         state
		reproduced, wantError bool
	}{
		"nothing was removed":     {state{2, 2}, state{2, 2}, true, false},
		"all was removed":         {state{2, 2}, state{}, false, false},
		"an entry is left":        {state{2, 2}, state{1, 0}, false, true},
		"entries without data":    {state{2, 2}, state{2, 0}, false, true},
		"data without entries":    {state{2, 2}, state{0, 2}, false, true},
		"there was nothing to do": {state{}, state{}, false, true},
		"only one entry before":   {state{1, 2}, state{1, 2}, false, true},
	} {
		symptoms, err := judge(c.before, c.after)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
