package datalog_add_entry_deadlock_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"no answers":                  {observation{}, true, false},
		"all succeed":                 {observation{many, true}, false, false},
		"the uploads fail":            {observation{0, true}, false, true},
		"some uploads succeed":        {observation{2, false}, false, true},
		"no answer after the uploads": {observation{many, false}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
