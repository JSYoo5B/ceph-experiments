package dashboard_evict_one_client_evicts_all_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		outcome               outcome
		reproduced, wantError bool
	}{
		"only the chosen one":        {outcome{Other: whole}, false, false},
		"both":                       {outcome{}, true, false},
		"none":                       {outcome{Chosen: whole, Other: whole}, false, true},
		"the other one cannot write": {outcome{Other: fate{Session: true}}, false, true},
		"only the other one":         {outcome{Chosen: whole}, false, true},
	} {
		symptoms, err := judge(c.outcome)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
