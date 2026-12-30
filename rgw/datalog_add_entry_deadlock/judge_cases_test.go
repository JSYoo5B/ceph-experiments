package datalog_add_entry_deadlock_test

import "testing"

func TestJudge(t *testing.T) {
	for name, c := range map[string]struct {
		observation
		symptom, failure bool
	}{
		"no answers":                  {observation{0, many, silent}, true, false},
		"all succeed":                 {observation{many, 0, 200}, false, false},
		"the uploads fail":            {observation{0, 0, 200}, false, true},
		"some uploads succeed":        {observation{2, many - 2, silent}, false, true},
		"only the uploads hang":       {observation{0, many, 200}, false, true},
		"no answer after the uploads": {observation{many, 0, silent}, false, true},
		"the gateway has ended":       {observation{0, 0, broken}, false, true},
		"it ends after the uploads":   {observation{0, many, broken}, false, true},
		"it is busy":                  {observation{many, 0, 503}, false, true},
	} {
		symptoms, err := judge(c.observation)
		if (len(symptoms) > 0) != c.symptom || (err != nil) != c.failure {
			t.Errorf("%s: got %q, %v", name, symptoms, err)
		}
	}
}
