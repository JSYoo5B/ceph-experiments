package lc_expiry_versioning_suspended_test

import "testing"

func TestJudge(t *testing.T) {
	there := state{Status: 200, Listed: true, Stored: true}
	for name, c := range map[string]struct {
		plain, suspended      state
		reproduced, wantError bool
	}{
		"the object stays":            {gone, there, true, false},
		"both expired":                {gone, gone, false, false},
		"nothing expired":             {there, there, false, true},
		"only the other one expired":  {there, gone, false, true},
		"listed, but not readable":    {gone, state{Status: 404, Listed: true, Stored: true}, true, false},
		"listed, but not stored":      {gone, state{Status: 404, Listed: true}, false, true},
		"stored, but not listed":      {gone, state{Status: 404, Stored: true}, false, true},
		"the other one is stored":     {state{Status: 404, Stored: true}, there, false, true},
		"readable, but not listed":    {gone, state{Status: 200}, false, true},
		"an error instead of a state": {gone, state{Status: 500}, false, true},
		"listed, with an error":       {gone, state{Status: 500, Listed: true, Stored: true}, false, true},
	} {
		symptoms, err := judge(c.plain, c.suspended)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
