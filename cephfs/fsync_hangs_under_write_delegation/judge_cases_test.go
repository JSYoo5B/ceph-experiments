package fsync_hangs_under_write_delegation_test

import "testing"

func TestJudge(t *testing.T) {
	failed := answer{Answered: true, Result: -5}
	for name, c := range map[string]struct {
		control, delegated    answer
		reproduced, wantError bool
	}{
		"both return":        {succeeded, succeeded, false, false},
		"it does not return": {succeeded, answer{}, true, false},
		"it fails":           {succeeded, failed, false, true},
		"none returns":       {answer{}, answer{}, false, true},
		"the control fails":  {failed, succeeded, false, true},
	} {
		symptoms, err := judge(c.control, c.delegated)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
