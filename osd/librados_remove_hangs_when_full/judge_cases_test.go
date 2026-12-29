package librados_remove_hangs_when_full_test

import "testing"

func TestFullQuota(t *testing.T) {
	for flags, want := range map[string]bool{
		"hashpspool,full,full_quota": true,
		"hashpspool,full":            false,
		"hashpspool":                 false,
		"":                           false,
	} {
		if got := fullQuota(flags); got != want {
			t.Errorf("%q: %t", flags, got)
		}
	}
}

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		operation             operation
		reproduced, wantError bool
	}{
		"no answer":             {operation{"timeout", true}, true, false},
		"removed":               {operation{"done", false}, false, false},
		"no answer, but gone":   {operation{"timeout", false}, false, true},
		"answered, still there": {operation{"done", true}, false, true},
	} {
		symptoms, err := judge(c.operation)
		if (err != nil) != c.wantError || (len(symptoms) > 0) != c.reproduced {
			t.Errorf("%s: %q, %v", name, symptoms, err)
		}
	}
}
