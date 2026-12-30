package deep_tree_subvolume_purge_stuck_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		result                result
		reproduced, wantError bool
	}{
		"it stays with the error":    {result{RecursionError: true}, true, false},
		"it is purged":               {result{Purged: true}, false, false},
		"it stays for another cause": {result{}, false, true},
		"it is purged with an error": {result{Purged: true, RecursionError: true}, false, true},
	} {
		symptoms, err := judge(c.result)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
